"""clip_tagger 의 요청/응답 처리와 태그 묶음 테스트 (모델 없이 가짜 점수로).

실행: python -m unittest discover -s tools/autotag
"""

import io
import json
import os
import sys
import tempfile
import types
import unittest

import numpy as np

sys.path.insert(0, os.path.dirname(__file__))
import clip_tagger  # noqa: E402

VOCAB = [
    {"tag": "portrait", "prompt": "a portrait photo of a person"},
    {"tag": "landscape", "prompt": "a landscape photo of nature"},
    {"tag": "indoor", "prompt": "a photo taken indoors"},
    {"tag": "outdoor", "prompt": "a photo taken outdoors"},
    {"tag": "night", "prompt": "a photo taken at night"},
    {"tag": "brand-new", "prompt": "a photo of something new"},
]


class FakeEncoder:
    """사진 특징을 파일 내용(JSON 배열)에서 읽는 가짜 CLIP. 0번 축이 자연·야외 문장과 맞는다."""

    scale = 5.0

    def __init__(self, tilt=0.0):
        self.images = 0
        self.tilt = tilt

    def image(self, path):
        self.images += 1
        with open(path, encoding="utf-8") as f:
            v = np.array(json.load(f), dtype=np.float32)
        return v / np.linalg.norm(v)

    def texts(self, texts):
        out = np.zeros((len(texts), 8), dtype=np.float32)
        for i, t in enumerate(texts):
            out[i, 0 if ("nature" in t or "outdoors" in t) else 1] = 1
            out[i, 2] = self.tilt
        return out / np.linalg.norm(out, axis=1, keepdims=True)


class PlanTest(unittest.TestCase):
    def test_groups_and_unknown_tags(self):
        groups = clip_tagger.plan(VOCAB)
        tags = [[v["tag"] for v in items] for items, _ in groups]
        self.assertIn(["portrait", "landscape"], tags)
        self.assertIn(["indoor", "outdoor"], tags)
        self.assertIn(["night"], tags)
        # GROUPS 에 없는 새 태그도 빠지지 않는다
        self.assertIn(["brand-new"], tags)


class DeviceTest(unittest.TestCase):
    def test_pick_device(self):
        for choice, available, build, want in [
            ("auto", True, True, ("cuda", "")),
            ("gpu", True, True, ("cuda", "")),
            ("cpu", True, True, ("cpu", "")),
            ("auto", False, False, ("cpu", "cpu_build")),
            ("gpu", False, True, ("cpu", "no_gpu")),
        ]:
            with self.subTest(choice=choice, available=available):
                self.assertEqual(clip_tagger.pick_device(choice, available, build), want)

    def encoder(self, device):
        """모델과 PyTorch 없이 장치 전환만 보는 ClipEncoder."""
        enc = clip_tagger.ClipEncoder.__new__(clip_tagger.ClipEncoder)
        enc.device = device
        enc.runtime = {"device": device, "deviceName": "RTX", "reason": "", "detail": ""}
        enc.moved = []
        enc.model = types.SimpleNamespace(to=enc.moved.append)
        return enc

    def test_gpu_error_moves_to_cpu(self):
        enc = self.encoder("cuda")

        def compute():
            if enc.device == "cuda":
                raise RuntimeError("CUDA out of memory.\nmore")
            return "ok"

        self.assertEqual(enc._run(compute), "ok")
        self.assertEqual(enc.moved, ["cpu"])
        self.assertEqual(
            enc.runtime,
            {"device": "cpu", "deviceName": "", "reason": "gpu_failed", "detail": "CUDA out of memory."},
        )

    def test_cpu_error_is_raised(self):
        enc = self.encoder("cpu")

        def compute():
            raise RuntimeError("bad input")

        with self.assertRaises(RuntimeError):
            enc._run(compute)


class TaggerTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.dir = tmp.name
        self.model_path = os.path.join(self.dir, "learned", "model.json")

    def photo(self, name, vector):
        p = os.path.join(self.dir, name)
        with open(p, "w", encoding="utf-8") as f:
            json.dump([float(x) for x in vector], f)
        return p

    def serve(self, tagger, *reqs):
        out = io.StringIO()
        lines = [r if isinstance(r, str) else json.dumps(r) for r in reqs]
        clip_tagger.serve(io.StringIO("\n".join(lines) + "\n"), out, tagger)
        return [json.loads(l) for l in out.getvalue().splitlines()]

    def test_response_per_request(self):
        img = self.photo("x.jpg", [1, 0, 0, 0, 0, 0, 0, 0])
        [resp] = self.serve(clip_tagger.Tagger(FakeEncoder()), {"id": 7, "image": img, "vocabulary": VOCAB})
        self.assertEqual(resp["id"], 7)
        by_tag = {l["tag"]: l["confidence"] for l in resp["labels"]}
        self.assertEqual(set(by_tag), {v["tag"] for v in VOCAB})
        self.assertGreater(by_tag["landscape"], 0.5)
        self.assertGreater(by_tag["outdoor"], by_tag["indoor"])
        self.assertLess(by_tag["night"], 0.5)
        confs = [l["confidence"] for l in resp["labels"]]
        self.assertEqual(confs, sorted(confs, reverse=True))
        self.assertFalse(any("learned" in l for l in resp["labels"]))
        self.assertNotIn("runtime", resp)

    def test_reports_runtime(self):
        img = self.photo("x.jpg", [1, 0, 0, 0, 0, 0, 0, 0])
        enc = FakeEncoder()
        enc.runtime = {"device": "cuda", "reason": ""}
        tagger = clip_tagger.Tagger(enc, self.model_path)
        status, analyzed = self.serve(
            tagger, {"id": 1, "op": "status"}, {"id": 2, "image": img, "vocabulary": VOCAB}
        )
        self.assertEqual(status["runtime"], {"device": "cuda", "reason": "", "photoMs": None})
        self.assertGreaterEqual(analyzed["runtime"]["photoMs"], 0)

    def test_bad_request_keeps_running(self):
        img = self.photo("x.jpg", [1, 0, 0, 0, 0, 0, 0, 0])
        good = {"id": 2, "image": img, "vocabulary": VOCAB}
        out = self.serve(clip_tagger.Tagger(FakeEncoder()), "not json", {"id": 1}, "", {"id": 4, "op": "nope"}, good)
        self.assertEqual([r["id"] for r in out], [None, 1, 4, 2])
        self.assertEqual(["error" in r for r in out], [True, True, True, False])

    def test_learns_and_remembers(self):
        # 3번 축이 있는 사진은 사실 '야간'인데 CLIP(가짜)은 모른다. 직접 단 태그로 배운다.
        rng = np.random.default_rng(1)
        samples = []
        for i in range(24):
            v = rng.normal(0, 0.15, 8)
            v[1] += 1
            v[3] += 1.0 if i % 2 else 0
            tags = {"night": i % 2} if i < 12 else {}
            samples.append({"image": self.photo(f"{i}.jpg", v), "group": str(i), "tags": tags})
        samples.append({"image": os.path.join(self.dir, "gone.jpg"), "tags": {"night": 1}})
        enc = FakeEncoder()
        tagger = clip_tagger.Tagger(enc, self.model_path)
        train = {"id": 1, "op": "train", "vocabulary": VOCAB, "samples": samples}
        night = {"id": 2, "image": self.photo("n.jpg", [0, 1, 0, 1, 0, 0, 0, 0]), "vocabulary": VOCAB}
        day = {"id": 3, "image": self.photo("d.jpg", [0, 1, 0, 0, 0, 0, 0, 0]), "vocabulary": VOCAB}
        trained, n, d = self.serve(tagger, train, night, day)
        self.assertEqual(trained["learned"]["labels"], 12)
        self.assertEqual(trained["learned"]["tags"], ["night"])
        m = trained["learned"]["metrics"]
        self.assertGreater(m["after"], m["before"])

        def conf(resp):
            return next(l for l in resp["labels"] if l["tag"] == "night")

        self.assertGreater(conf(n)["confidence"], 0.5)
        self.assertTrue(conf(n)["learned"])
        self.assertLess(conf(d)["confidence"], 0.5)

        # 특징은 저장해 두고 다시 계산하지 않는다
        before = enc.images
        self.serve(tagger, train)
        self.assertEqual(enc.images, before)

        # 다시 띄워도 기억한다. 다른 CLIP 모델이면 쓰지 않는다
        again = clip_tagger.Tagger(FakeEncoder(), self.model_path)
        self.assertEqual(self.serve(again, night)[0]["labels"], n["labels"])
        other = clip_tagger.Tagger(FakeEncoder(tilt=1.0), self.model_path)
        self.assertEqual(self.serve(other, {"id": 1, "op": "status"})[0]["learned"]["labels"], 0)

    def test_learning_needs_model_path(self):
        [r] = self.serve(clip_tagger.Tagger(FakeEncoder()), {"id": 1, "op": "status"})
        self.assertIn("AUTOTAG_MODEL_PATH", r["error"])


if __name__ == "__main__":
    unittest.main()
