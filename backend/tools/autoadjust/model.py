"""내 편집을 배우는 보정 모델.

예측값 = 기본 자동 보정(auto-levels) + 사용자가 보통 더 고치는 만큼(delta).
delta 는 두 가지를 섞어 계산한다:
  1. ridge 회귀: 사진 특징 → delta. 적은 데이터에서도 크게 틀리지 않게 규제를 세게 건다.
  2. 비슷한 사진(kNN): ridge 가 못 맞힌 나머지를, 특징이 가까운 과거 편집에서 가져온다.
편집이 적을 때는 delta 를 0(또는 사전값 prior)으로 끌어당겨서, 몇 장만으로 과하게 바뀌지 않게 한다.

저장은 JSON 하나다 (pickle 을 쓰지 않아 파일을 열어 봐도 안전하고 사람이 읽을 수 있다).
"""

from __future__ import annotations

import json
import os
import tempfile
import time

import numpy as np

import color
import features

VERSION = 1
METHOD = "personal-v1"
BASE_METHOD = "auto-levels-v1"

MIN_SAMPLES = 3  # 이보다 적으면 학습하지 않고 기본 자동 보정(+prior)만 쓴다
SHRINK = 5.0  # n 장일 때 학습한 delta 를 n/(n+SHRINK) 만큼만 믿는다
KNN_K = 5
KNN_WEIGHT = 0.5
LAMBDAS = (1.0, 10.0, 100.0)

PRIORS = {
    # 피부를 밝고 맑게: 밝기 +20, 대비 -10, 채도 -10 (Lightroom 피부 보정 튜토리얼 값을 4개 슬라이더로 옮긴 것).
    # 사진 전체에 걸리는 값이라, 피부가 보이는 만큼만 (피부 화소 5% 이상이면 전부) 적용한다.
    "skin-bright": {"brightness": 0.2, "contrast": -0.1, "saturation": -0.1, "warmth": 0.0},
}
SKIN_FULL = 0.05
_SKIN_IDX = features.NAMES.index("skin_frac")


class Model:
    def __init__(self, prior: str | None = None):
        if prior and prior not in PRIORS:
            raise ValueError(f"unknown prior {prior!r} (choose from {', '.join(PRIORS)})")
        self.prior = prior
        self.n = 0
        self.trained_at: str | None = None
        self.metrics: dict = {}
        self.mean = self.std = self.W = self.b = self.X = self.R = None
        self.lam = LAMBDAS[-1]

    # ---------- 예측 ----------

    def prior_delta(self, feat: np.ndarray) -> np.ndarray:
        if not self.prior:
            return np.zeros(len(color.KEYS))
        weight = min(1.0, feat[_SKIN_IDX] / SKIN_FULL)
        return weight * color.to_vector(PRIORS[self.prior])

    def predict_delta(self, feat: np.ndarray) -> np.ndarray:
        prior = self.prior_delta(feat)
        if self.n < MIN_SAMPLES or self.W is None:
            return prior
        z = (feat - self.mean) / self.std
        learned = z @ self.W + self.b
        if self.X is not None and len(self.X):
            learned = learned + KNN_WEIGHT * _knn(self.X, self.R, z, KNN_K)
        s = self.n / (self.n + SHRINK)
        return s * learned + (1 - s) * prior

    def method(self) -> str:
        name = METHOD if self.n >= MIN_SAMPLES and self.W is not None else BASE_METHOD
        return f"{name}+{self.prior}" if self.prior else name

    def suggest(self, feat: np.ndarray, baseline: dict) -> dict:
        return color.to_dict(color.to_vector(baseline) + self.predict_delta(feat))

    # ---------- 학습 ----------

    def fit(self, X: np.ndarray, Y: np.ndarray) -> "Model":
        """X: (n, 특징 수), Y: (n, 4) 사용자 최종값 - 기본 자동 보정값."""
        self.n = len(X)
        self.trained_at = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
        if self.n < MIN_SAMPLES:
            self.W = None
            return self
        self.lam = _pick_lambda(X, Y) if self.n >= 10 else LAMBDAS[-1]
        self.mean, self.std, self.W, self.b = _ridge(X, Y, self.lam)
        Z = (X - self.mean) / self.std
        self.X = Z
        self.R = Y - (Z @ self.W + self.b)
        return self

    def evaluate(self, X: np.ndarray, Y: np.ndarray) -> dict:
        """k-겹 교차 검증: 처음 보는 사진에서 기본 자동 보정과 이 모델 중 어느 쪽이 내 최종값에 가까운지.
        mae 는 슬라이더 값(-1~1) 평균 절대 오차. 화면의 -100~100 으로는 100 을 곱하면 된다."""
        n = len(X)
        if n < 6:
            return {}
        folds = min(5, n)
        idx = np.arange(n)
        err_base, err_model = [], []
        for f in range(folds):
            test = idx[f::folds]
            train = np.setdiff1d(idx, test)
            m = Model(self.prior).fit(X[train], Y[train])
            for i in test:
                err_base.append(np.abs(Y[i]).mean())  # 기본 자동 보정 = delta 0
                err_model.append(np.abs(Y[i] - m.predict_delta(X[i])).mean())
        return {
            "folds": folds,
            "baselineMae": round(float(np.mean(err_base)), 4),
            "modelMae": round(float(np.mean(err_model)), 4),
        }

    # ---------- 저장 ----------

    def to_json(self) -> dict:
        arr = lambda a: None if a is None else np.asarray(a).round(6).tolist()  # noqa: E731
        return {
            "version": VERSION,
            "method": self.method(),
            "prior": self.prior,
            "n": self.n,
            "trainedAt": self.trained_at,
            "metrics": self.metrics,
            "featureNames": features.NAMES,
            "lambda": self.lam,
            "mean": arr(self.mean),
            "std": arr(self.std),
            "W": arr(self.W),
            "b": arr(self.b),
            "X": arr(self.X),
            "R": arr(self.R),
        }

    @classmethod
    def from_json(cls, data: dict, prior: str | None = None) -> "Model":
        m = cls(prior)
        if data.get("version") != VERSION or data.get("featureNames") != features.NAMES:
            return m  # 특징이 바뀐 옛 모델은 버리고 다시 학습한다
        m.n = int(data.get("n", 0))
        m.trained_at = data.get("trainedAt")
        m.metrics = data.get("metrics") or {}
        m.lam = float(data.get("lambda", LAMBDAS[-1]))
        get = lambda k: None if data.get(k) is None else np.asarray(data[k], dtype=np.float64)  # noqa: E731
        m.mean, m.std, m.W, m.b, m.X, m.R = (get(k) for k in ("mean", "std", "W", "b", "X", "R"))
        return m

    def save(self, path: str) -> None:
        os.makedirs(os.path.dirname(os.path.abspath(path)), exist_ok=True)
        fd, tmp = tempfile.mkstemp(dir=os.path.dirname(os.path.abspath(path)), suffix=".tmp")
        with os.fdopen(fd, "w", encoding="utf-8") as f:
            json.dump(self.to_json(), f)
        os.replace(tmp, path)  # 쓰다 끊겨도 옛 모델이 남게

    @classmethod
    def load(cls, path: str, prior: str | None = None) -> "Model":
        try:
            with open(path, encoding="utf-8") as f:
                return cls.from_json(json.load(f), prior)
        except FileNotFoundError:
            return cls(prior)


def _ridge(X: np.ndarray, Y: np.ndarray, lam: float):
    mean = X.mean(axis=0)
    std = X.std(axis=0)
    std[std < 1e-6] = 1.0
    Z = (X - mean) / std
    b = Y.mean(axis=0)
    W = np.linalg.solve(Z.T @ Z + lam * np.eye(Z.shape[1]), Z.T @ (Y - b))
    return mean, std, W, b


def _pick_lambda(X: np.ndarray, Y: np.ndarray) -> float:
    """3겹 교차 검증으로 규제 세기를 고른다."""
    n = len(X)
    idx = np.arange(n)
    best, best_err = LAMBDAS[-1], np.inf
    for lam in LAMBDAS:
        errs = []
        for f in range(3):
            test = idx[f::3]
            train = np.setdiff1d(idx, test)
            mean, std, W, b = _ridge(X[train], Y[train], lam)
            errs.append(np.abs(Y[test] - (((X[test] - mean) / std) @ W + b)).mean())
        if np.mean(errs) < best_err - 1e-9:
            best, best_err = lam, float(np.mean(errs))
    return best


def _knn(X: np.ndarray, R: np.ndarray, z: np.ndarray, k: int) -> np.ndarray:
    d = np.sqrt(((X - z) ** 2).sum(axis=1))
    k = min(k, len(X))
    near = np.argsort(d)[:k]
    w = 1.0 / (d[near] + 1e-3)
    return (R[near] * w[:, None]).sum(axis=0) / w.sum()
