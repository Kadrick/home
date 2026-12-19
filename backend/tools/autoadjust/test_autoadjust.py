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
                {"id": 2, "op": "train", "samples": samples},
                {"id": 3, "op": "suggest", "image": samples[0]["image"], "baseline": {"brightness": 0.1}},
            ],
        )
        self.assertEqual(status, {"id": 1, "samples": 0, "method": "auto-levels-v1", "trainedAt": None, "metrics": {}})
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
