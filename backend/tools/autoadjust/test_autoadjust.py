import io
import json
import os
import tempfile
import unittest

import autoadjust
from testutil import photo


class ProtocolTest(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.tmp = self._tmp.name
        self.model_path = os.path.join(self.tmp, "model.json")

    def tearDown(self):
        self._tmp.cleanup()

    def run_lines(self, engine, reqs):
        out = io.StringIO()
        autoadjust.serve(engine, io.StringIO("".join(json.dumps(r) + "\n" for r in reqs) + "\n"), out)
        return [json.loads(line) for line in out.getvalue().splitlines()]

    def test_train_then_suggest(self):
        samples = []
        for i in range(8):
            b = 0.2 + i * 0.08
            img = photo(os.path.join(self.tmp, f"{i}.jpg"), b, seed=i)
            samples.append({"image": img, "baseline": {"brightness": 0.1}, "target": {"brightness": 0.3, "contrast": -0.1}})
        samples.append({"image": os.path.join(self.tmp, "gone.jpg"), "baseline": {}, "target": {}})
        engine = autoadjust.Engine(self.model_path)
        status, train, sug = self.run_lines(
            engine,
            [
                {"id": 1, "op": "status"},
                {"id": 2, "op": "train", "samples": samples, "tagsKey": "k1"},
                {"id": 3, "op": "suggest", "image": samples[0]["image"], "baseline": {"brightness": 0.1}},
            ],
        )
        self.assertEqual(status, {"id": 1, "samples": 0, "method": "auto-levels-v1", "trainedAt": None, "metrics": {}, "tags": [], "subjects": {}, "tagsKey": ""})
        self.assertEqual(train["id"], 2)
        self.assertEqual(train["samples"], 8)
        self.assertEqual(train["skipped"], 1)
        self.assertEqual(train["method"], "personal-v1")
        self.assertIn("modelMae", train["metrics"])
        self.assertEqual(sug["id"], 3)
        self.assertEqual(sug["method"], "personal-v1")
        self.assertEqual(sug["samples"], 8)
        # 늘 밝기 +0.2, 대비 -0.1 을 더한 사람 → 그쪽으로 (편집 8장이라 일부만 믿는다)
        self.assertGreater(sug["adjust"]["brightness"], 0.18)
        self.assertLess(sug["adjust"]["contrast"], -0.04)
        # 새로 띄워도 저장한 모델을 읽는다
        self.assertEqual(autoadjust.Engine(self.model_path).model.n, 8)
        self.assertEqual(autoadjust.Engine(self.model_path).status()["tagsKey"], "k1")

    def test_tags_change_the_suggestion(self):
        samples = []
        for i in range(24):
            tag, warmth = ("category:cosplay", 0.4) if i % 2 else ("category:landscape", -0.4)
            img = photo(os.path.join(self.tmp, f"t{i}.jpg"), 0.3 + (i // 2) * 0.03, seed=i)
            samples.append({"image": img, "baseline": {}, "target": {"warmth": warmth}, "tags": [tag]})
        ask = {"op": "suggest", "image": samples[0]["image"], "baseline": {}}
        train, cosplay, landscape, untagged = self.run_lines(
            autoadjust.Engine(self.model_path),
            [
                {"id": 1, "op": "train", "samples": samples},
                {**ask, "id": 2, "tags": ["category:cosplay"]},
                {**ask, "id": 3, "tags": ["category:landscape"]},
                {**ask, "id": 4},
            ],
        )
        self.assertEqual(train["tags"], ["category:cosplay", "category:landscape"])
        self.assertLess(train["metrics"]["modelMae"], train["metrics"]["colorMae"])
        self.assertGreater(cosplay["adjust"]["warmth"], 0.15)
        self.assertLess(landscape["adjust"]["warmth"], -0.15)
        self.assertLess(abs(untagged["adjust"]["warmth"]), 0.15)

    def test_portrait_edits_stay_on_portraits(self):
        # 인물 사진만 13장 배운 상태
        samples = []
        for i in range(13):
            img = photo(os.path.join(self.tmp, f"p{i}.jpg"), 0.3 + i * 0.03, skin=0.2, seed=i)
            tags = ["category:cosplay", "category:outdoor"] if i % 2 else ["category:portrait"]
            samples.append({"image": img, "baseline": {}, "target": {}, "extra": {"exposure": 0.4}, "tags": tags})
        ask = {"op": "suggest", "image": samples[4]["image"], "baseline": {"contrast": 0.2}}

        def suggest(engine):
            names = ["category:cosplay", "category:landscape", "category:food", "category:outdoor"]
            return self.run_lines(engine, [{**ask, "id": i, "tags": [t]} for i, t in enumerate(names)])

        engine = autoadjust.Engine(self.model_path, "skin-bright")
        (train,) = self.run_lines(engine, [{"id": 1, "op": "train", "samples": samples}])
        self.assertEqual(train["subjects"], {"people": 13})
        cosplay, landscape, food, unknown = suggest(engine)
        self.assertGreater(cosplay["extra"]["exposure"], 0.25)
        self.assertEqual(cosplay["samples"], 13)
        for other in (landscape, food):
            self.assertEqual(other["adjust"]["contrast"], 0.2)
            self.assertFalse(any(other["extra"].values()))
            self.assertEqual((other["method"], other["samples"]), ("auto-levels-v1", 0))
        self.assertGreater(unknown["extra"]["exposure"], 0.25)  # 주제를 모르면 지금까지처럼
        # 풍경 3장을 배우면 풍경은 풍경대로, 인물은 그대로
        for i in range(3):
            img = photo(os.path.join(self.tmp, f"l{i}.jpg"), 0.3 + i * 0.1, seed=50 + i)
            samples.append({"image": img, "baseline": {}, "target": {"saturation": 0.4}, "tags": ["category:landscape"]})
        (train,) = self.run_lines(engine, [{"id": 1, "op": "train", "samples": samples}])
        self.assertEqual(train["subjects"], {"landscape": 3, "people": 13})
        for e in (engine, autoadjust.Engine(self.model_path, "skin-bright")):  # 다시 읽어도 같다
            again, landscape, food, _ = suggest(e)
            self.assertEqual(again, cosplay)
            self.assertGreater(landscape["adjust"]["saturation"], 0.1)
            self.assertAlmostEqual(landscape["extra"].get("exposure", 0), 0, places=3)
            self.assertEqual(food["samples"], 0)

    def test_learns_grade_items_i_use(self):
        samples = []
        for i in range(12):
            img = photo(os.path.join(self.tmp, f"g{i}.jpg"), 0.3 + i * 0.03, seed=i)
            extra = {"exposure": 0.4, "curve.rgb.2": -0.05}
            if i == 0:
                extra["tint"] = 0.9  # 한 번만 해 본 것은 배우지 않는다
            samples.append({"image": img, "baseline": {}, "target": {"brightness": 0.05}, "extra": extra})
        train, sug = self.run_lines(
            autoadjust.Engine(self.model_path),
            [
                {"id": 1, "op": "train", "samples": samples},
                {"id": 2, "op": "suggest", "image": samples[3]["image"], "baseline": {}},
            ],
        )
        self.assertLess(train["metrics"]["modelMae"], train["metrics"]["baselineMae"])
        self.assertEqual(sorted(sug["extra"]), ["curve.rgb.2", "exposure"])
        self.assertGreater(sug["extra"]["exposure"], 0.25)
        self.assertLess(sug["adjust"]["brightness"], 0.06)  # 노출로 올린 것을 밝기로 착각하지 않는다
        # 새로 띄워도 같은 값
        again = self.run_lines(
            autoadjust.Engine(self.model_path), [{"id": 2, "op": "suggest", "image": samples[3]["image"], "baseline": {}}]
        )
        self.assertEqual(again[0], sug)

    def test_errors_keep_serving(self):
        engine = autoadjust.Engine(self.model_path)
        bad, unknown, ok = self.run_lines(
            engine,
            [
                {"id": 1, "op": "suggest", "image": os.path.join(self.tmp, "none.jpg")},
                {"id": 2, "op": "fly"},
                {"id": 3, "op": "status"},
            ],
        )
        self.assertEqual(bad["id"], 1)
        self.assertIn("error", bad)
        self.assertIn("unknown op", unknown["error"])
        self.assertEqual(ok["samples"], 0)


if __name__ == "__main__":
    unittest.main()
