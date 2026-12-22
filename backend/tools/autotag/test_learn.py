"""learn.py 테스트: 배운 태그가 좋아지고, 정답이 부족하거나 엉뚱하면 CLIP 결과를 지킨다."""

import os
import sys
import unittest

import numpy as np

sys.path.insert(0, os.path.dirname(__file__))
import learn  # noqa: E402

DIM = 64


def photos(rng, n, direction, strength):
    """공통 방향 + 잡음 + 태그 방향(strength) 을 가진 길이 1 특징."""
    common = np.zeros(DIM)
    common[0] = 2.0
    v = common + rng.normal(0, 0.15, (n, DIM)) + np.outer(strength, direction)
    return v / np.linalg.norm(v, axis=1, keepdims=True)


class LearnTest(unittest.TestCase):
    def setUp(self):
        self.rng = np.random.default_rng(7)
        self.dir = np.zeros(DIM)
        self.dir[5] = 1.0
        self.probe = np.eye(DIM)[0]

    def run_train(self, x, zero, labels):
        groups = [str(i) for i in range(len(x))]
        return learn.train(x, np.reshape(zero, (-1, 1)), np.reshape(labels, (-1, 1)), groups, ["cosplay"], self.probe)

    def test_positive_only_labels_do_not_tag_everything(self):
        # 사용자는 놓친 코스프레에만 태그를 단다 (전부 1). 배경 사진은 정답 없음.
        cos = photos(self.rng, 12, self.dir, np.ones(12))
        rest = photos(self.rng, 60, self.dir, np.zeros(60))
        model = self.run_train(np.vstack([cos, rest]), np.full(72, 0.2), [1.0] * 12 + [np.nan] * 60)
        self.assertIn("cosplay", model["heads"])
        self.assertEqual(model["metrics"]["before"], 0)
        self.assertGreaterEqual(model["metrics"]["after"], 10)
        new_cos = photos(self.rng, 30, self.dir, np.ones(30))
        new_rest = photos(self.rng, 30, self.dir, np.zeros(30))
        p = [learn.apply(model, v, {"cosplay": 0.2})["cosplay"] for v in np.vstack([new_cos, new_rest])]
        self.assertGreater(np.mean(np.array(p[:30]) > 0.5), 0.85)
        self.assertLess(np.mean(np.array(p[30:]) > 0.5), 0.1)

    def test_too_few_or_random_labels_keep_clip(self):
        x = photos(self.rng, 40, self.dir, np.zeros(40))
        few = self.run_train(x, np.full(40, 0.3), [1.0] * 3 + [np.nan] * 37)
        self.assertEqual(few["heads"], {})
        self.assertEqual(few["labels"], 3)
        # CLIP 이 이미 다 맞히면 바꾸지 않아도 된다. 바꾸더라도 나빠지면 안 된다
        y = np.array([1.0, 0.0] * 20)
        good = self.run_train(x, np.where(y == 1, 0.97, 0.03), y)
        self.assertEqual(good["metrics"]["after"], good["metrics"]["before"])

    def test_overrules_confident_clip(self):
        # CLIP 이 0.97 로 확신한 태그를 계속 지우면 보정은 반드시 내려가는 쪽이어야 한다.
        for confidence, answer in [(0.97, 0.0), (0.03, 1.0), (0.999, 0.0)]:
            wrong = photos(self.rng, 8, self.dir, np.ones(8))
            rest = photos(self.rng, 8, self.dir, np.zeros(8))
            zero = [confidence] * 8 + [0.5] * 8
            model = self.run_train(np.vstack([wrong, rest]), zero, [answer] * 8 + [np.nan] * 8)
            self.assertIn("cosplay", model["heads"], confidence)
            new = photos(self.rng, 5, self.dir, np.ones(5))
            for v in new:
                p = learn.apply(model, v, {"cosplay": confidence})["cosplay"]
                self.assertEqual(p < 0.5, answer == 0.0, (confidence, p))

    def test_fit_reaches_the_minimum(self):
        x = np.hstack([self.rng.normal(0, 1, (40, 10)), np.ones((40, 1))])
        y = (x[:, 0] > 0).astype(float)
        offset, weight = np.full(40, 4.0), np.ones(40)
        for lam in learn.LAMBDAS:
            beta = learn.fit(x, offset, y, weight, lam)
            grad = x.T @ (weight * (learn.sigmoid(offset + x @ beta) - y)) + lam * beta
            self.assertLess(np.abs(grad).max(), 1e-3)

    def test_same_group_stays_in_one_fold(self):
        fold = learn.folds_of(["a", "a", "b", "c", "b", "d"])
        self.assertEqual(fold[0], fold[1])
        self.assertEqual(fold[2], fold[4])
        # 모두 한 사진의 편집본이면 시험할 수 없으니 배우지 않는다
        x = photos(self.rng, 6, self.dir, np.ones(6))
        m = learn.train(x, np.full((6, 1), 0.2), np.ones((6, 1)), ["a"] * 6, ["cosplay"], self.probe)
        self.assertEqual(m["heads"], {})


if __name__ == "__main__":
    unittest.main()
