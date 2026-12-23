"""자동 태깅용 로컬 분석기 (AUTOTAG_ANALYZERS=command).

서버가 이 스크립트를 한 번 띄워 두고, 표준 입력으로 JSON 요청을 한 줄씩 보낸다:
    {"id": 1, "image": "/abs/path.jpg", "vocabulary": [{"tag": "landscape", "prompt": "...", "hint": "..."}]}
응답은 표준 출력에 JSON 한 줄:
    {"id": 1, "labels": [{"tag": "landscape", "confidence": 0.83}]}
"op" 가 있으면 학습 요청이다 (직접 고친 태그 배우기, learn.py):
    {"id": 2, "op": "train", "threshold": 0.5, "vocabulary": [...],
     "samples": [{"image": "/abs/a.jpg", "group": "원본 id", "tags": {"cosplay": 1, "food": 0}}]}
    {"id": 3, "op": "status"}
    → {"id": 2, "learned": {"labels": 42, "tags": ["cosplay"], "trainedAt": "...", "metrics": {...}}}
모든 응답에는 지금 어디서 돌고 있는지가 함께 있다 (서버 화면의 "AI 모델" 카드에 보인다):
    "runtime": {"device": "cuda", "deviceName": "NVIDIA GeForce ...", "reason": "", "detail": "",
                "library": "PyTorch 2.14.1+cu130", "model": "CLIP ViT-B/32", "photoMs": 12.3}
    reason 은 GPU 를 쓰려고 했지만 CPU 로 도는 이유다: cpu_build(CPU 용 PyTorch), no_gpu(GPU 를 못 찾음),
    gpu_failed(GPU 에서 오류가 남, 이유는 detail)
연산 장치는 환경 변수 AUTOTAG_DEVICE(auto, cpu, gpu) 또는 --device 로 고른다. GPU 를 쓸 수 없으면
멈추지 않고 CPU 로 돈다.
학습한 모델은 환경 변수 AUTOTAG_MODEL_PATH 에 저장한다 (서버가 정해 준다).
로그·경고는 표준 오류로만 쓴다 (표준 출력은 응답 전용).

모델은 CLIP(이미지-텍스트) 제로샷 분류다. 태그마다 서로 배타적인 묶음(예: 실내/야외,
야간/낮)을 만들어 그 안에서 softmax 하므로, 결과 confidence 를 0~1 확률처럼 쓸 수 있다.

설치:  서버 PC 에서 home autotag install 한 번이면 된다 (Python 환경, 모델, 설정까지).
직접 하려면:  pip install -r requirements.txt   (처음 실행 때 모델을 내려받는다, 약 600MB)
실행:  .env 에 AUTOTAG_ANALYZERS=builtin,command
              AUTOTAG_COMMAND=python tools/autotag/clip_tagger.py
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import tempfile
import time
from typing import Callable, Iterable, Sequence

import numpy as np

import learn

# 묶음: (묶음 안 태그들, 어떤 태그에도 해당하지 않을 때의 대조 문장들)
# 같은 묶음 안에서 softmax 하므로 태그끼리 확률을 나눠 갖는다.
GROUPS: list[tuple[list[str], list[str]]] = [
    (
        ["portrait", "group", "landscape", "cityscape", "architecture", "food", "animal", "plant", "vehicle"],
        ["a photo of an everyday object", "an abstract or blurry photo"],
    ),
    (["cosplay"], ["a photo of a person in everyday clothes", "a photo without people"]),
    (["indoor", "outdoor"], []),
    (["night"], ["a photo taken in daylight", "a brightly lit indoor photo"]),
    (["monochrome"], ["a color photo"]),
]

Scorer = Callable[[object, Sequence[str]], list[float]]
"""사진(특징)과 문장 목록을 받아 문장별 softmax 확률을 돌려주는 함수."""


def plan(vocabulary: Iterable[dict]) -> list[tuple[list[dict], list[str]]]:
    """vocabulary 를 GROUPS 에 맞춰 묶는다. GROUPS 에 없는 새 태그는 혼자 '일반 사진'과 비교한다."""
    by_tag = {v["tag"]: v for v in vocabulary}
    used: set[str] = set()
    out: list[tuple[list[dict], list[str]]] = []
    for tags, negatives in GROUPS:
        items = [by_tag[t] for t in tags if t in by_tag]
        if items:
            out.append((items, negatives))
            used.update(v["tag"] for v in items)
    for tag, v in by_tag.items():
        if tag not in used:
            out.append(([v], ["a photo"]))
    return out


def classify(image, vocabulary: list[dict], score: Scorer) -> list[dict]:
    labels = []
    for items, negatives in plan(vocabulary):
        probs = score(image, [v["prompt"] for v in items] + negatives)
        for v, p in zip(items, probs):
            labels.append({"tag": v["tag"], "confidence": round(float(p), 4)})
    labels.sort(key=lambda l: -l["confidence"])
    return labels


class Tagger:
    """CLIP 분류 + 직접 고친 태그로 배운 보정.

    encoder 는 image(path) → 특징, texts(문장들) → 특징들, scale 을 가진 객체다 (특징은 길이 1).
    """

    def __init__(self, encoder, model_path: str = ""):
        self.encoder = encoder
        self.model_path = model_path
        self.text_cache: dict[tuple[str, ...], np.ndarray] = {}
        self.probe = encoder.texts(["a photo"])[0]
        self.model = None
        self.photo_ms: float | None = None  # 마지막 사진 한 장을 분석한 시간
        if model_path:
            model = learn.load(model_path)
            if learn.usable(model, self.probe):
                self.model = model

    def score(self, vector, texts: Sequence[str]) -> list[float]:
        key = tuple(texts)
        if key not in self.text_cache:
            self.text_cache[key] = self.encoder.texts(list(texts))
        z = self.encoder.scale * (self.text_cache[key] @ vector)
        e = np.exp(z - z.max())
        return (e / e.sum()).tolist()

    def zero_shot(self, vector, vocabulary: list[dict]) -> list[dict]:
        return classify(vector, vocabulary, self.score)

    def analyze(self, req: dict) -> dict:
        start = time.perf_counter()
        vector = self.encoder.image(req["image"])
        labels = self.zero_shot(vector, req["vocabulary"])
        self.photo_ms = round((time.perf_counter() - start) * 1000, 1)
        if self.model:
            learned = learn.apply(self.model, vector, {l["tag"]: l["confidence"] for l in labels})
            for l in labels:
                if l["tag"] in learned:
                    l["confidence"] = round(learned[l["tag"]], 4)
                    l["learned"] = True
            labels.sort(key=lambda l: -l["confidence"])
        return {"labels": labels}

    def runtime(self) -> dict | None:
        """어느 장치에서 도는지. 도중에 GPU 에서 CPU 로 바뀔 수 있으므로 응답할 때마다 새로 읽는다."""
        info = getattr(self.encoder, "runtime", None)
        return info and {**info, "photoMs": self.photo_ms}

    def status(self, req: dict) -> dict:
        if not self.model_path:
            raise ValueError("AUTOTAG_MODEL_PATH is not set")
        return {"learned": learn.summary(self.model)}

    def train(self, req: dict) -> dict:
        if not self.model_path:
            raise ValueError("AUTOTAG_MODEL_PATH is not set")
        vocabulary = req["vocabulary"]
        tags = [v["tag"] for v in vocabulary]
        cache_path = os.path.splitext(self.model_path)[0] + "-vectors.npz"
        cached = learn.load_vectors(cache_path)
        if any(v.shape != self.probe.shape for v in cached.values()) or not self._same_clip(cached):
            cached = {}
        kept = {_PROBE_KEY: self.probe}
        vectors, zero, labels, groups = [], [], [], []
        for sample in req["samples"]:
            try:
                st = os.stat(sample["image"])
                key = f"{sample['image']}|{st.st_size}|{st.st_mtime_ns}"
                vector = cached[key] if key in cached else self.encoder.image(sample["image"])
            except Exception as e:  # 못 읽는 사진 하나 때문에 학습 전체를 멈추지 않는다
                print(f"clip_tagger: skip {sample.get('image')}: {e}", file=sys.stderr, flush=True)
                continue
            kept[key] = vector
            probs = {l["tag"]: l["confidence"] for l in self.zero_shot(vector, vocabulary)}
            vectors.append(vector)
            zero.append([probs[t] for t in tags])
            labels.append([sample.get("tags", {}).get(t, np.nan) for t in tags])
            groups.append(sample.get("group") or sample["image"])
        if not vectors:
            raise ValueError("no readable samples")
        learn.save_vectors(cache_path, kept)
        model = learn.train(vectors, zero, labels, groups, tags, self.probe, req.get("threshold", 0.5))
        learn.save(self.model_path, model)
        self.model = model
        return self.status(req)

    def _same_clip(self, cached: dict) -> bool:
        return _PROBE_KEY in cached and float(cached[_PROBE_KEY] @ self.probe) > 0.999


_PROBE_KEY = "probe"


def serve(stdin, stdout, tagger: Tagger) -> None:
    ops = {"analyze": tagger.analyze, "train": tagger.train, "status": tagger.status}
    for line in stdin:
        line = line.strip()
        if not line:
            continue
        req_id = None
        try:
            req = json.loads(line)
            req_id = req.get("id")
            resp = {"id": req_id, **ops[req.get("op", "analyze")](req)}
        except Exception as e:  # 요청 하나가 실패해도 프로세스는 계속 산다
            resp = {"id": req_id, "error": f"{type(e).__name__}: {e}"}
        if runtime := tagger.runtime():
            resp["runtime"] = runtime
        stdout.write(json.dumps(resp, ensure_ascii=False) + "\n")
        stdout.flush()


def pick_device(choice: str, cuda_available: bool, cuda_build: bool) -> tuple[str, str]:
    """고른 값(auto, cpu, gpu)으로 쓸 장치와, GPU 를 못 쓰는 이유를 정한다."""
    if choice == "cpu":
        return "cpu", ""
    if cuda_available:
        return "cuda", ""
    return "cpu", "no_gpu" if cuda_build else "cpu_build"


class ClipEncoder:
    def __init__(self, model_name: str, device: str = "auto"):
        import torch  # 무거운 라이브러리는 실제로 쓸 때만 읽는다
        from transformers import CLIPModel, CLIPProcessor

        self.torch = torch
        self.device, reason = pick_device(device, torch.cuda.is_available(), torch.version.cuda is not None)
        self.model = CLIPModel.from_pretrained(model_name).eval()
        self.processor = CLIPProcessor.from_pretrained(model_name)
        vision = self.model.config.vision_config
        size = {768: "B", 1024: "L", 1280: "H"}.get(vision.hidden_size, "?")
        self.runtime = {
            "device": self.device,
            "deviceName": "",
            "reason": reason,
            "detail": "",
            "library": f"PyTorch {torch.__version__}",
            "model": f"CLIP ViT-{size}/{vision.patch_size}",
        }
        self._run(lambda: self.model.to(self.device))
        if self.device == "cuda":
            self.runtime["deviceName"] = torch.cuda.get_device_name(0)
        self.scale = float(self.model.logit_scale.exp())
        print(f"clip_tagger: {model_name} on {self.device} {reason}", file=sys.stderr, flush=True)

    def _run(self, compute):
        """GPU 에서 오류가 나면(게임이 GPU 메모리를 다 쓰는 등) CPU 로 옮겨 다시 한다."""
        try:
            return compute()
        except RuntimeError as e:  # torch.cuda.OutOfMemoryError 도 RuntimeError 다
            if self.device != "cuda":
                raise
            print(f"clip_tagger: GPU failed, using the CPU: {e}", file=sys.stderr, flush=True)
            self.device = "cpu"
            self.runtime.update(device="cpu", deviceName="", reason="gpu_failed", detail=str(e).splitlines()[0][:300])
            self.model.to("cpu")
        return compute()

    def _unit(self, out) -> np.ndarray:
        # transformers 5 부터는 텐서가 아니라 pooler_output 에 특징을 담은 객체를 돌려준다.
        f = out if self.torch.is_tensor(out) else out.pooler_output
        return (f / f.norm(dim=-1, keepdim=True)).float().cpu().numpy()

    def _features(self, method, inputs) -> np.ndarray:
        with self.torch.no_grad():
            return self._run(lambda: self._unit(method(**inputs.to(self.device))))

    def image(self, path: str) -> np.ndarray:
        from PIL import Image

        with Image.open(path) as im:
            inputs = self.processor(images=im.convert("RGB"), return_tensors="pt")
        return self._features(self.model.get_image_features, inputs)[0]

    def texts(self, texts: list[str]) -> np.ndarray:
        inputs = self.processor(text=texts, return_tensors="pt", padding=True)
        return self._features(self.model.get_text_features, inputs)


def download(model_name: str, target: str) -> None:
    """모델을 target 폴더에 저장한다. 서비스 계정에서도 인터넷 없이 바로 읽을 수 있게 된다."""
    from transformers import CLIPModel, CLIPProcessor

    parent = os.path.dirname(os.path.abspath(target))
    os.makedirs(parent, exist_ok=True)
    # 내 계정의 Hugging Face 캐시에 같은 모델이 한 벌 더 남지 않게 임시 폴더로 받는다.
    with tempfile.TemporaryDirectory(dir=parent, ignore_cleanup_errors=True) as cache:
        model = CLIPModel.from_pretrained(model_name, cache_dir=cache)
        processor = CLIPProcessor.from_pretrained(model_name, cache_dir=cache)
        model.save_pretrained(target)
        processor.save_pretrained(target)
        del model


def main(argv: list[str] | None = None) -> None:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--model", default="openai/clip-vit-base-patch32", help="Hugging Face CLIP 모델 이름")
    ap.add_argument(
        "--device",
        default=(os.environ.get("AUTOTAG_DEVICE") or "auto").strip().lower(),
        choices=["auto", "cpu", "gpu", "cuda"],
        help="auto(GPU 가 있으면 GPU), cpu, gpu",
    )
    ap.add_argument("--download", metavar="DIR", help="모델을 DIR 에 저장하고 끝낸다")
    args = ap.parse_args(argv)
    if args.download:
        download(args.model, args.download)
        return
    sys.stdin.reconfigure(encoding="utf-8")
    sys.stdout.reconfigure(encoding="utf-8")
    serve(sys.stdin, sys.stdout, Tagger(ClipEncoder(args.model, args.device), os.environ.get("AUTOTAG_MODEL_PATH", "")))


if __name__ == "__main__":
    main()
