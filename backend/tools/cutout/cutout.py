"""사진에서 인물만 가려내는 프로그램 (편집 화면의 "배경" 탭, CUTOUT_COMMAND).

서버가 이 스크립트를 띄워 두고, 표준 입력으로 JSON 요청을 한 줄씩 보낸다.
응답은 표준 출력에 JSON 한 줄. 로그는 표준 오류로만 쓴다 (표준 출력은 응답 전용).

  요청:  {"id":1,"op":"mask","image":"/abs/a.jpg"}
     →  {"id":1,"mask":"<PNG base64>","model":"birefnet","runtime":{...}}   흑백 PNG, 흰색 = 인물, 긴 변 1024 까지
  상태:  {"id":2,"op":"status"}
     →  {"id":2,"model":"birefnet","runtime":{"device":"dml","deviceName":"","reason":"","library":"onnxruntime 1.24.4"}}
     device 는 cpu, dml(Windows GPU), cuda. reason 은 GPU 를 못 쓴 이유: cpu_build(CPU 판 라이브러리), gpu_failed
  실패:  {"id":N,"error":"..."}

모델은 저장소에 넣지 않고 설치할 때 이 PC 로만 내려받는다 (사진은 밖으로 나가지 않는다).

  birefnet  BiRefNet general-lite (MIT, 224MB). 머리카락까지 잘 나누지만 CPU 로 돌면 메모리를 7GB 쯤 쓴다.
  large     BiRefNet general (MIT, 973MB). 가장 정확하다. 그래픽 메모리가 8GB 이상일 때 골라 쓴다.
  isnet     IS-Net general-use (Apache-2.0, 179MB). 조금 덜 정확하지만 가볍고 빠르다.

GPU 가 있으면 GPU 로 돌리고, 없거나 도중에 실패하면 CPU 로 이어서 한다.
Windows 는 DirectML(NVIDIA·AMD·Intel 모두), Linux 는 onnxruntime-gpu 를 따로 설치했을 때 CUDA 를 쓴다.
CUTOUT_DEVICE=auto(기본) | gpu | cpu. gpu 도 못 쓰면 CPU 로 돌고 이유를 알려 준다.

설치:  pip install -r requirements.txt
       python cutout.py --download MODEL_DIR   (PC 메모리를 보고 모델을 고른다)
"""

from __future__ import annotations

import argparse
import base64
import hashlib
import io
import json
import os
import sys
import urllib.request

import numpy as np
from PIL import Image, ImageOps

RELEASE = "https://github.com/danielgatis/rembg/releases/download/v0.0.0/"
INPUT = 1024  # 두 모델 모두 1024 x 1024 로 배웠다
MASK_SIDE = 1024
BIG_MEMORY = 15 * 1024**3  # 16GB PC 는 하드웨어가 조금 떼어 가서 15GB 대로 보인다

# 앞에서부터 되는 것을 쓴다. 그래픽이 두 개인 PC 에서는 DirectML 에 빠른 쪽을 부탁한다.
GPUS = [
    ("dml", "DmlExecutionProvider", {"performance_preference": "high_performance", "device_filter": "gpu"}),
    ("dml", "DmlExecutionProvider", {}),
    ("cuda", "CUDAExecutionProvider", {}),
]

MODELS = {
    "birefnet": {
        "file": "BiRefNet-general-bb_swin_v1_tiny-epoch_232.onnx",
        "md5": "4fab47adc4ff364be1713e97b7e66334",
        "mean": (0.485, 0.456, 0.406),
        "std": (0.229, 0.224, 0.225),
        "sigmoid": True,
    },
    "large": {
        "file": "BiRefNet-general-epoch_244.onnx",
        "md5": "7a35a0141cbbc80de11d9c9a28f52697",
        "mean": (0.485, 0.456, 0.406),
        "std": (0.229, 0.224, 0.225),
        "sigmoid": True,
    },
    "isnet": {
        "file": "isnet-general-use.onnx",
        "md5": "fc16ebd8b0c10d971d3513d564d01e29",
        "mean": (0.5, 0.5, 0.5),
        "std": (1.0, 1.0, 1.0),
        "sigmoid": False,
    },
}


def open_session(path: str, device: str, ort=None):
    """모델을 열어 (session, 실행 상태) 를 돌려준다. device 가 cpu 가 아니면 GPU 부터 해 본다."""
    if ort is None:
        import onnxruntime as ort  # 무거운 라이브러리는 실제로 쓸 때만 읽는다

    def options():
        o = ort.SessionOptions()
        o.enable_cpu_mem_arena = False  # 한 장 하고 나면 메모리를 돌려준다
        o.enable_mem_pattern = False  # DirectML 은 이것과 병렬 실행을 지원하지 않는다
        o.execution_mode = ort.ExecutionMode.ORT_SEQUENTIAL
        return o

    def runtime(used, reason=""):
        return {"device": used, "deviceName": "", "reason": reason, "library": f"onnxruntime {ort.__version__}"}

    reason = "" if device == "cpu" else "cpu_build"
    if device != "cpu":
        for short, name, settings in GPUS:
            if name not in ort.get_available_providers():
                continue
            reason = "gpu_failed"
            try:
                session = ort.InferenceSession(path, options(), providers=[(name, settings), "CPUExecutionProvider"])
                if name in session.get_providers():  # GPU 를 못 열면 오류 없이 CPU 만 남기도 한다
                    return session, runtime(short)
            except Exception as e:  # noqa: BLE001 - 드라이버마다 오류 종류가 다르다. CPU 로는 된다
                print(f"cutout: {name} is not usable: {e}", file=sys.stderr, flush=True)
    return ort.InferenceSession(path, options(), providers=["CPUExecutionProvider"]), runtime("cpu", reason)


class Cutter:
    """ONNX 모델 하나. opener(device) 는 (session, 실행 상태) 를 돌려준다 (테스트에서 바꿔 끼운다)."""

    def __init__(self, kind: str, opener, device: str = "auto"):
        self.kind, self.spec, self.opener = kind, MODELS[kind], opener
        self.session, self.runtime = opener(device)
        print(f"cutout: {kind} on {self.runtime['device']}", file=sys.stderr, flush=True)

    @classmethod
    def load(cls, folder: str, device: str = "auto") -> "Cutter":
        kind = next((k for k, m in MODELS.items() if os.path.exists(os.path.join(folder, m["file"]))), None)
        if kind is None:
            raise FileNotFoundError(f"no model in {folder}")
        path = os.path.join(folder, MODELS[kind]["file"])
        return cls(kind, lambda d: open_session(path, d), device)

    def predict(self, x: np.ndarray) -> np.ndarray:
        try:
            return self._run(x)
        except Exception as e:  # noqa: BLE001 - 그래픽 메모리 부족, 드라이버 재시작 등
            if self.runtime["device"] == "cpu":
                raise
            print(f"cutout: GPU failed, using the CPU: {e}", file=sys.stderr, flush=True)
            self.session = None  # 그래픽 메모리부터 돌려준다
            self.session, self.runtime = self.opener("cpu")
            self.runtime = {**self.runtime, "reason": "gpu_failed"}
            return self._run(x)

    def _run(self, x: np.ndarray) -> np.ndarray:
        out = np.asarray(self.session.run(None, {self.session.get_inputs()[0].name: x})[0], dtype=np.float32)[0, 0]
        if not np.isfinite(out).all():
            raise ValueError("the model returned broken numbers")
        return out

    def mask(self, image: Image.Image) -> Image.Image:
        small = image.convert("RGB").resize((INPUT, INPUT), Image.Resampling.LANCZOS)
        x = np.asarray(small, dtype=np.float32) / 255
        x = (x - np.array(self.spec["mean"], np.float32)) / np.array(self.spec["std"], np.float32)
        out = self.predict(x.transpose(2, 0, 1)[None])
        if self.spec["sigmoid"]:
            out = 1 / (1 + np.exp(-np.clip(out, -50, 50)))
        else:
            # IS-Net 은 값의 범위가 사진마다 달라서 가장 확실한 곳을 1 로 맞춘다.
            low, high = float(out.min()), float(out.max())
            out = (out - low) / (high - low) if high - low > 1e-6 else np.zeros_like(out)
        scale = min(1.0, MASK_SIDE / max(image.size))
        size = tuple(max(1, round(v * scale)) for v in image.size)
        return Image.fromarray((np.clip(out, 0, 1) * 255 + 0.5).astype(np.uint8)).resize(
            size, Image.Resampling.BILINEAR
        )

    def handle(self, req: dict) -> dict:
        op = req.get("op", "mask")
        state = {"model": self.kind, "runtime": self.runtime}
        if op == "status":
            return state
        if op != "mask":
            raise ValueError(f"unknown op {op!r}")
        with Image.open(req["image"]) as im:
            mask = self.mask(ImageOps.exif_transpose(im))
        buf = io.BytesIO()
        mask.save(buf, "PNG")
        # state 는 만들기 전의 상태다. 하다가 CPU 로 바뀌었을 수 있으니 다시 읽는다.
        return {**state, "runtime": self.runtime, "mask": base64.b64encode(buf.getvalue()).decode("ascii")}


def serve(cutter: Cutter, stdin, stdout) -> None:
    for line in stdin:
        line = line.strip()
        if not line:
            continue
        req_id = None
        try:
            req = json.loads(line)
            req_id = req.get("id")
            resp = cutter.handle(req)
        except Exception as e:  # noqa: BLE001 - 사진 하나가 실패해도 프로세스는 계속 산다
            resp = {"error": f"{type(e).__name__}: {e}"}
        resp["id"] = req_id
        stdout.write(json.dumps(resp, ensure_ascii=False) + "\n")
        stdout.flush()


def total_memory() -> int:
    """이 PC 의 전체 메모리(바이트). 알 수 없으면 0."""
    try:
        if sys.platform == "win32":
            import ctypes

            class Status(ctypes.Structure):
                _fields_ = [("length", ctypes.c_ulong), ("load", ctypes.c_ulong)] + [
                    (name, ctypes.c_ulonglong)
                    for name in ("total", "avail", "total_page", "avail_page", "total_virtual", "avail_virtual", "ext")
                ]

            status = Status()
            status.length = ctypes.sizeof(Status)
            return int(status.total) if ctypes.windll.kernel32.GlobalMemoryStatusEx(ctypes.byref(status)) else 0
        return os.sysconf("SC_PAGE_SIZE") * os.sysconf("SC_PHYS_PAGES")
    except (OSError, ValueError, AttributeError):
        return 0


def choose(memory: int) -> str:
    return "birefnet" if memory >= BIG_MEMORY else "isnet"


def download(kind: str, folder: str, opener=urllib.request.urlopen) -> None:
    """모델을 folder 에 받는다. 내용이 맞는지 확인한 뒤에만 제자리에 놓고, 다른 모델은 지운다."""
    os.makedirs(folder, exist_ok=True)
    spec = MODELS[kind]
    target = os.path.join(folder, spec["file"])
    if not os.path.exists(target):
        partial = target + ".part"
        digest = hashlib.md5(usedforsecurity=False)
        try:
            with opener(RELEASE + spec["file"]) as resp, open(partial, "wb") as f:
                while chunk := resp.read(1 << 20):
                    f.write(chunk)
                    digest.update(chunk)
            if digest.hexdigest() != spec["md5"]:
                raise ValueError("the downloaded model is damaged, run the install again")
            os.replace(partial, target)
        finally:
            if os.path.exists(partial):
                os.remove(partial)
    for other, m in MODELS.items():
        path = os.path.join(folder, m["file"])
        if other != kind and os.path.exists(path):
            os.remove(path)


def main(argv: list[str] | None = None) -> None:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--model", metavar="DIR", help="모델을 받아 둔 폴더")
    ap.add_argument("--download", metavar="DIR", help="모델을 DIR 에 받고 끝낸다")
    ap.add_argument("--kind", choices=["auto", *MODELS], default="auto", help="받을 모델 (auto: 메모리를 보고 birefnet 이나 isnet)")
    args = ap.parse_args(argv)
    if args.download:
        kind = choose(total_memory()) if args.kind == "auto" else args.kind
        print(f"model: {kind}", flush=True)
        download(kind, args.download)
        return
    if not args.model:
        ap.error("--model is required")
    sys.stdin.reconfigure(encoding="utf-8")
    sys.stdout.reconfigure(encoding="utf-8")
    serve(Cutter.load(args.model, os.environ.get("CUTOUT_DEVICE") or "auto"), sys.stdin, sys.stdout)


if __name__ == "__main__":
    main()
