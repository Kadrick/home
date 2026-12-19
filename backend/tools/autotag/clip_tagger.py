"""자동 태깅용 로컬 분석기 (AUTOTAG_ANALYZERS=command).

서버가 이 스크립트를 한 번 띄워 두고, 표준 입력으로 JSON 요청을 한 줄씩 보낸다:
    {"id": 1, "image": "/abs/path.jpg", "vocabulary": [{"tag": "landscape", "prompt": "...", "hint": "..."}]}
응답은 표준 출력에 JSON 한 줄:
    {"id": 1, "labels": [{"tag": "landscape", "confidence": 0.83}]}
로그·경고는 표준 오류로만 쓴다 (표준 출력은 응답 전용).

모델은 CLIP(이미지-텍스트) 제로샷 분류다. 태그마다 서로 배타적인 묶음(예: 실내/야외,
야간/낮)을 만들어 그 안에서 softmax 하므로, 결과 confidence 를 0~1 확률처럼 쓸 수 있다.

설치:  pip install -r requirements.txt   (처음 실행 때 모델을 내려받는다, 약 600MB)
실행:  .env 에 AUTOTAG_ANALYZERS=builtin,command
              AUTOTAG_COMMAND=python tools/autotag/clip_tagger.py
"""

from __future__ import annotations

import argparse
import json
import sys
from typing import Callable, Iterable, Sequence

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

Scorer = Callable[[str, Sequence[str]], list[float]]
"""이미지 경로와 문장 목록을 받아 문장별 softmax 확률을 돌려주는 함수."""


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


def classify(image: str, vocabulary: list[dict], score: Scorer) -> list[dict]:
    labels = []
    for items, negatives in plan(vocabulary):
        probs = score(image, [v["prompt"] for v in items] + negatives)
        for v, p in zip(items, probs):
            labels.append({"tag": v["tag"], "confidence": round(float(p), 4)})
    labels.sort(key=lambda l: -l["confidence"])
    return labels


def serve(stdin, stdout, score: Scorer) -> None:
    for line in stdin:
        line = line.strip()
        if not line:
            continue
        req_id = None
        try:
            req = json.loads(line)
            req_id = req.get("id")
            labels = classify(req["image"], req["vocabulary"], score)
            resp = {"id": req_id, "labels": labels}
        except Exception as e:  # 요청 하나가 실패해도 프로세스는 계속 산다
            resp = {"id": req_id, "error": f"{type(e).__name__}: {e}"}
        stdout.write(json.dumps(resp, ensure_ascii=False) + "\n")
        stdout.flush()


def clip_scorer(model_name: str, device: str | None) -> Scorer:
    import torch  # 무거운 라이브러리는 실제로 쓸 때만 읽는다
    from PIL import Image
    from transformers import CLIPModel, CLIPProcessor

    device = device or ("cuda" if torch.cuda.is_available() else "cpu")
    print(f"clip_tagger: loading {model_name} on {device}", file=sys.stderr, flush=True)
    model = CLIPModel.from_pretrained(model_name).to(device).eval()
    processor = CLIPProcessor.from_pretrained(model_name)
    cache: dict[str, object] = {}

    @torch.no_grad()
    def image_features(path: str):
        # 한 요청 안에서 여러 묶음이 같은 사진을 쓰므로 마지막 사진의 특징을 재사용한다.
        if path not in cache:
            cache.clear()
            with Image.open(path) as im:
                inputs = processor(images=im.convert("RGB"), return_tensors="pt").to(device)
            f = model.get_image_features(**inputs)
            cache[path] = f / f.norm(dim=-1, keepdim=True)
        return cache[path]

    @torch.no_grad()
    def score(path: str, texts: Sequence[str]) -> list[float]:
        img = image_features(path)
        inputs = processor(text=list(texts), return_tensors="pt", padding=True).to(device)
        t = model.get_text_features(**inputs)
        t = t / t.norm(dim=-1, keepdim=True)
        logits = model.logit_scale.exp() * img @ t.T
        return logits.softmax(dim=-1)[0].tolist()

    return score


def main(argv: list[str] | None = None) -> None:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--model", default="openai/clip-vit-base-patch32", help="Hugging Face CLIP 모델 이름")
    ap.add_argument("--device", default=None, help="cpu 또는 cuda (기본: 자동)")
    args = ap.parse_args(argv)
    sys.stdin.reconfigure(encoding="utf-8")
    sys.stdout.reconfigure(encoding="utf-8")
    serve(sys.stdin, sys.stdout, clip_scorer(args.model, args.device))


if __name__ == "__main__":
    main()
