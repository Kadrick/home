"""모델 없이 돌리는 테스트: 모델 대신 정해진 값을 돌려주는 세션을 끼운다."""

import base64
import hashlib
import io
import json
import os
import tempfile
import unittest
from types import SimpleNamespace
from unittest import mock

import numpy as np
from PIL import Image

import cutout


class FakeSession:
    """왼쪽 절반을 인물이라고 답한다."""

    def __init__(self, low, high):
        self.low, self.high, self.seen = low, high, None

    def get_inputs(self):
        return [SimpleNamespace(name="x")]

    def run(self, _, inputs):
        self.seen = inputs["x"]
        out = np.full((1, 1, cutout.INPUT, cutout.INPUT), self.low, np.float32)
        out[..., : cutout.INPUT // 2] = self.high
        return [out]


def cutter(kind, session, device="cpu"):
    return cutout.Cutter(kind, lambda _: (session, {"device": device}))


class FakeRuntime:
    """onnxruntime 흉내. works 에 있는 장치만 열린다."""

    __version__ = "1.0"
    SessionOptions = SimpleNamespace
    ExecutionMode = SimpleNamespace(ORT_SEQUENTIAL=0)

    def __init__(self, available, works):
        self.available, self.works, self.tried = available, works, []

    def get_available_providers(self):
        return self.available

    def InferenceSession(self, path, options, providers):
        first = providers[0] if isinstance(providers[0], str) else providers[0][0]
        self.tried.append(providers[0])
        if first not in self.works:
            raise RuntimeError("no device")
        return SimpleNamespace(get_providers=lambda: [first, "CPUExecutionProvider"])


class CutoutTest(unittest.TestCase):
    def test_mask_size_and_sides(self):
        for kind, low, high in (("birefnet", -20, 20), ("isnet", 0.1, 0.7)):
            session = FakeSession(low, high)
            mask = cutter(kind, session).mask(Image.new("RGB", (2048, 1024), "white"))
            self.assertEqual(mask.size, (1024, 512))
            self.assertEqual((mask.getpixel((100, 200)), mask.getpixel((900, 200))), (255, 0))
            self.assertEqual(session.seen.shape, (1, 3, 1024, 1024))
            spec = cutout.MODELS[kind]
            self.assertAlmostEqual(float(session.seen[0, 0, 0, 0]), (1 - spec["mean"][0]) / spec["std"][0], places=4)

    def test_nothing_found_is_empty(self):
        mask = cutter("isnet", FakeSession(0.3, 0.3)).mask(Image.new("RGB", (40, 30)))
        self.assertEqual(mask.getextrema(), (0, 0))
        # 확신이 낮은 BiRefNet 결과를 억지로 1 까지 키우지 않는다
        mask = cutter("birefnet", FakeSession(-9, -5)).mask(Image.new("RGB", (40, 30)))
        self.assertLess(mask.getextrema()[1], 5)

    def test_serve_turns_photo_upright_and_survives_errors(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "a.jpg")
            exif = Image.Exif()
            exif[0x0112] = 6
            Image.new("RGB", (80, 40), "gray").save(path, exif=exif)
            lines = [{"id": 1, "op": "mask", "image": os.path.join(tmp, "none.jpg")}, {"id": 2, "op": "x"},
                     {"id": 3, "op": "mask", "image": path}]
            out = io.StringIO()
            cutout.serve(cutter("birefnet", FakeSession(-20, 20)),
                         io.StringIO("\n".join(map(json.dumps, lines)) + "\n\n"), out)
        got = [json.loads(line) for line in out.getvalue().splitlines()]
        self.assertEqual([g["id"] for g in got], [1, 2, 3])
        self.assertIn("FileNotFoundError", got[0]["error"])
        self.assertIn("unknown op", got[1]["error"])
        with Image.open(io.BytesIO(base64.b64decode(got[2]["mask"]))) as im:
            self.assertEqual((im.format, im.mode, im.size), ("PNG", "L", (40, 80)))

    def test_gpu_first_then_cpu(self):
        dml, cuda, cpu = "DmlExecutionProvider", "CUDAExecutionProvider", "CPUExecutionProvider"
        for available, works, device, want in (
            ([dml, cpu], [dml, cpu], "auto", ("dml", "")),
            ([cuda, cpu], [cuda, cpu], "auto", ("cuda", "")),
            ([dml, cpu], [cpu], "gpu", ("cpu", "gpu_failed")),
            ([cpu], [cpu], "auto", ("cpu", "cpu_build")),
            ([dml, cpu], [dml, cpu], "cpu", ("cpu", "")),
        ):
            runtime = FakeRuntime(available, works)
            got = cutout.open_session("m", device, runtime)[1]
            self.assertEqual((got["device"], got["reason"]), want, (available, works, device))
            self.assertEqual(got["library"], "onnxruntime 1.0")
        self.assertEqual(runtime.tried, [cpu])

    def test_gpu_failure_while_running_continues_on_cpu(self):
        good, asked = FakeSession(-20, 20), []
        for broken in (mock.Mock(run=mock.Mock(side_effect=RuntimeError("device removed"))), FakeSession(np.nan, 1)):
            asked.clear()

            def opener(device):
                asked.append(device)
                return (good, {"device": "cpu"}) if device == "cpu" else (broken, {"device": "dml"})

            c = cutout.Cutter("birefnet", opener)
            self.assertEqual(c.handle({"op": "status"}), {"model": "birefnet", "runtime": {"device": "dml"}})
            self.assertEqual(c.mask(Image.new("RGB", (40, 30))).getpixel((5, 5)), 255)
            self.assertEqual((asked, c.runtime), (["auto", "cpu"], {"device": "cpu", "reason": "gpu_failed"}))

    def test_choose_by_memory(self):
        self.assertEqual(cutout.choose(int(15.8 * 1024**3)), "birefnet")
        self.assertEqual(cutout.choose(8 * 1024**3), "isnet")
        self.assertEqual(cutout.choose(0), "isnet")
        self.assertGreater(cutout.total_memory(), 0)

    def test_download_checks_content_and_replaces_other_model(self):
        body = b"model"
        spec = {**cutout.MODELS["isnet"], "md5": hashlib.md5(body).hexdigest()}
        with tempfile.TemporaryDirectory() as tmp, mock.patch.dict(cutout.MODELS, {"isnet": spec}):
            old = os.path.join(tmp, cutout.MODELS["birefnet"]["file"])
            open(old, "wb").close()
            urls = []

            def opener(data):
                return lambda url: (urls.append(url), io.BytesIO(data))[1]

            with self.assertRaises(ValueError):
                cutout.download("isnet", tmp, opener(b"broken"))
            self.assertEqual(os.listdir(tmp), [os.path.basename(old)])
            cutout.download("isnet", tmp, opener(body))
            self.assertEqual(os.listdir(tmp), [spec["file"]])
            cutout.download("isnet", tmp, opener(body))  # 이미 있으면 다시 받지 않는다
            self.assertEqual(urls, [cutout.RELEASE + spec["file"]] * 2)


if __name__ == "__main__":
    unittest.main()
