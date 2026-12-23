import os
import tempfile
import unittest

import numpy as np

import color
import features
import model
from testutil import photo


def dataset(tmp, n, rule, seed=0):
    """rule(밝기) → 사용자가 자동 보정에 더하는 delta (4개)."""
    rng = np.random.default_rng(seed)
    X, Y = [], []
    for i in range(n):
        b = float(rng.uniform(0.15, 0.85))
        path = photo(os.path.join(tmp, f"{seed}-{i}.png"), b, seed=i)
        X.append(features.from_file(path, {}))
        Y.append(np.array(rule(b)))
    return np.array(X), np.array(Y)


# 어두운 사진일수록 밝기를 더 올리고, 대비는 늘 조금 낮추는 사람
def dark_lover(b):
    return [0.5 * (0.6 - b), -0.1, 0.0, 0.0]


class ModelTest(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.tmp = self._tmp.name

    def tearDown(self):
        self._tmp.cleanup()

    def test_few_samples_returns_baseline(self):
        X, Y = dataset(self.tmp, 2, dark_lover)
        m = model.Model().fit(X, Y)
        self.assertEqual(m.method(), "auto-levels-v1")
        np.testing.assert_array_equal(m.predict_delta(X[0]), np.zeros(4))
        base = {"brightness": 0.1, "contrast": 0.2, "saturation": 0, "warmth": 0}
        self.assertEqual(m.suggest(X[0], base), ({**base, "saturation": 0.0, "warmth": 0.0}, {}))

    def test_learns_personal_style(self):
        X, Y = dataset(self.tmp, 40, dark_lover)
        m = model.Model()
        metrics = m.evaluate(X, Y)
        m.fit(X, Y)
        self.assertEqual(m.method(), "personal-v1")
        # 처음 보는 사진에서도 기본 자동 보정보다 내 최종값에 훨씬 가깝다
        self.assertLess(metrics["modelMae"], metrics["baselineMae"] * 0.6)
        Xt, Yt = dataset(self.tmp, 10, dark_lover, seed=7)
        err = np.abs(np.array([m.predict_delta(x) for x in Xt]) - Yt).mean()
        self.assertLess(err, np.abs(Yt).mean() * 0.6)
        # 대비는 늘 -0.1 → 그쪽으로 간다
        self.assertLess(m.predict_delta(Xt[0])[1], -0.05)

    def test_save_load_roundtrip(self):
        X, Y = dataset(self.tmp, 12, dark_lover)
        m = model.Model().fit(X, Y)
        path = os.path.join(self.tmp, "sub", "model.json")
        m.save(path)
        again = model.Model.load(path)
        self.assertEqual(again.n, 12)
        np.testing.assert_allclose(again.predict_delta(X[3]), m.predict_delta(X[3]), atol=1e-4)

    def test_tags_learned_only_when_they_help(self):
        X, Y = dataset(self.tmp, 30, dark_lover)
        # 태그가 취향과 상관없으면 쓰지 않는다
        rng = np.random.default_rng(3)
        noise = [["a"] if rng.random() < 0.5 else ["b"] for _ in X]
        m = model.Model().learn(X, Y, noise)
        self.assertEqual(m.tags, [])
        self.assertNotIn("colorMae", m.metrics)
        # "night" 사진만 채도를 많이 올리는 사람. 드문 태그(rare)와 늘 붙는 태그(always)는 빠진다
        tags = [["always", "night"] if i % 3 == 0 else ["always"] for i in range(30)]
        tags[1].append("rare")
        Y2 = Y + np.array([[0, 0, 0.5 if "night" in t else 0, 0] for t in tags])
        m = model.Model().learn(X, Y2, tags)
        self.assertEqual(m.tags, ["night"])
        diff = m.predict_delta(X[1], ["night"]) - m.predict_delta(X[1], ["always"])
        self.assertGreater(diff[2], 0.25)
        # 저장했다 읽어도 같다
        path = os.path.join(self.tmp, "tags.json")
        m.save(path)
        again = model.Model.load(path)
        np.testing.assert_allclose(again.predict_delta(X[1], ["night"]), m.predict_delta(X[1], ["night"]), atol=1e-9)

    def test_few_edits_ignore_tags(self):
        X, Y = dataset(self.tmp, 8, dark_lover)
        m = model.Model().learn(X, Y, [["a"], ["b"]] * 4)
        self.assertEqual(m.tags, [])

    def test_missing_or_stale_model_starts_empty(self):
        self.assertEqual(model.Model.load(os.path.join(self.tmp, "none.json")).n, 0)
        stale = model.Model.from_json({"version": model.VERSION, "featureNames": ["old"], "n": 50})
        self.assertEqual(stale.n, 0)

    def test_skin_prior_only_where_skin_is(self):
        m = model.Model(prior="skin-bright")
        self.assertEqual(m.method(), "auto-levels-v1+skin-bright")
        no_skin = features.from_file(photo(os.path.join(self.tmp, "a.png"), 0.5), {})
        skin = features.from_file(photo(os.path.join(self.tmp, "b.png"), 0.5, skin=0.4), {})
        self.assertFalse(any(m.predict(no_skin).values()))
        self.assertEqual(m.predict(skin), model.PRIORS["skin-bright"])

    def test_prior_fades_when_i_do_not_use_it(self):
        names = model.extras_to_learn([{}] * 30, "skin-bright")
        self.assertEqual(names, sorted(model.PRIORS["skin-bright"]))
        X, Y = dataset(self.tmp, 30, dark_lover)
        m = model.Model("skin-bright", names).fit(X, np.hstack([Y, np.zeros((30, len(names)))]))
        skin = features.from_file(photo(os.path.join(self.tmp, "s.png"), 0.5, skin=0.4), {})
        self.assertLess(m.predict(skin)["exposure"], 0.12 * 0.2)
        # 저장한 뒤 설정에서 기본 성향을 바꿔도 읽을 수 있다
        path = os.path.join(self.tmp, "p.json")
        m.save(path)
        self.assertEqual(model.Model.load(path, None).suggest(skin, {})[1]["exposure"], 0.0)

    def test_subject(self):
        for tags, want in [
            ([], None),
            (["category:night", "general:x"], None),
            (["category:landscape", "category:portrait"], "people"),
            (["person:하루"], "people"),
            (["character:A:B"], "people"),
            (["category:cityscape"], "landscape"),
        ]:
            self.assertEqual(model.subject(tags), want, tags)

    def test_old_untagged_edits_still_count(self):
        X, Y = dataset(self.tmp, 12, dark_lover)
        # 태그 없는 편집뿐이면 주제를 가리지 않는다
        self.assertEqual(model.Model().learn(X, Y, [[]] * 12).pick(["category:food"]).n, 12)
        # 일부만 태그가 있으면 모르는 편집도 함께 배운다
        m = model.Model().learn(X, Y, [["category:portrait"]] * 4 + [[]] * 8)
        self.assertEqual(m.pick(["category:portrait"]).n, 12)
        self.assertEqual(m.pick(["category:food"]).n, 0)

    def test_unknown_prior(self):
        with self.assertRaises(ValueError):
            model.Model(prior="nope")


if __name__ == "__main__":
    unittest.main()
