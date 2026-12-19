"""clip_tagger 의 요청/응답 처리와 태그 묶음 테스트 (모델 없이 가짜 점수로).

실행: python -m unittest discover -s tools/autotag
"""

import io
import json
import os
import sys
import unittest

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


def fake_score(image, texts):
    # 'landscape', 'outdoor' 문장에 점수를 몰아준다. 나머지는 고르게.
    raw = [5.0 if ("nature" in t or "outdoors" in t) else 1.0 for t in texts]
    total = sum(raw)
    return [r / total for r in raw]


class PlanTest(unittest.TestCase):
    def test_groups_and_unknown_tags(self):
        groups = clip_tagger.plan(VOCAB)
        tags = [[v["tag"] for v in items] for items, _ in groups]
        self.assertIn(["portrait", "landscape"], tags)
        self.assertIn(["indoor", "outdoor"], tags)
        self.assertIn(["night"], tags)
        # GROUPS 에 없는 새 태그도 빠지지 않는다
        self.assertIn(["brand-new"], tags)


class ServeTest(unittest.TestCase):
    def run_serve(self, lines):
        out = io.StringIO()
        clip_tagger.serve(io.StringIO("\n".join(lines) + "\n"), out, fake_score)
        return [json.loads(l) for l in out.getvalue().splitlines()]

    def test_response_per_request(self):
        req = {"id": 7, "image": "/tmp/x.jpg", "vocabulary": VOCAB}
        [resp] = self.run_serve([json.dumps(req)])
        self.assertEqual(resp["id"], 7)
        by_tag = {l["tag"]: l["confidence"] for l in resp["labels"]}
        self.assertEqual(set(by_tag), {v["tag"] for v in VOCAB})
        self.assertGreater(by_tag["landscape"], 0.5)
        self.assertGreater(by_tag["outdoor"], by_tag["indoor"])
        self.assertLess(by_tag["night"], 0.5)
        # confidence 높은 순
        confs = [l["confidence"] for l in resp["labels"]]
        self.assertEqual(confs, sorted(confs, reverse=True))

    def test_bad_request_keeps_running(self):
        good = json.dumps({"id": 2, "image": "/tmp/x.jpg", "vocabulary": VOCAB})
        out = self.run_serve(["not json", '{"id": 1}', "", good])
        self.assertEqual(len(out), 3)
        self.assertIn("error", out[0])
        self.assertEqual(out[1]["id"], 1)
        self.assertIn("error", out[1])
        self.assertEqual(out[2]["id"], 2)
        self.assertNotIn("error", out[2])


if __name__ == "__main__":
    unittest.main()
