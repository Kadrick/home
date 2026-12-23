"""내 편집을 배우는 보정 모델.

예측값 = 기본 자동 보정(auto-levels) + 사용자가 보통 더 고치는 만큼(delta).
delta 는 두 가지를 섞어 계산한다:
  1. ridge 회귀: 사진 특징 → delta. 적은 데이터에서도 크게 틀리지 않게 규제를 세게 건다.
  2. 비슷한 사진(kNN): ridge 가 못 맞힌 나머지를, 특징이 가까운 과거 편집에서 가져온다.
태그(인물, 코스프레, 야간, 캐릭터, 행사, 모델 이름 등)가 있으면 ridge 회귀에 함께 넣는다. 사진 종류마다
다르게 고치는 습관을 배우려는 것이다. 태그는 편집이 적을 때 우연히 맞기 쉬워서, 처음 보는 사진으로
시험(교차 검증)했을 때 색만 본 것보다 나아질 때만 쓴다. 태그가 하나도 없는 사진은 색만으로 추천한다.
사진의 주제(인물, 풍경, 음식 등)는 태그로 나눠 따로 배운다. 인물 사진에서 배운 피부 보정을 풍경 사진에
권하지 않으려는 것이다. 아직 배우지 않은 주제에는 기본 자동 보정만 쓰고, 주제를 모르는 사진(태그 없음)은
모든 편집에서 배운 값으로 추천한다.
편집이 적을 때는 delta 를 0(또는 사전값 prior)으로 끌어당겨서, 몇 장만으로 과하게 바뀌지 않게 한다.

출력은 기본 슬라이더 4개(color.KEYS)와, 전문 보정(노출·하이라이트·색상별·곡선 등) 중 내가 실제로 쓰는
항목이다. 항목 이름은 서버가 정하고 여기서는 뜻을 모른 채 숫자로만 배운다. 그래서 편집 화면에
슬라이더가 늘어도 이 파일은 바꿀 필요가 없다.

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

VERSION = 4
METHOD = "personal-v1"
BASE_METHOD = "auto-levels-v1"

MIN_SAMPLES = 3  # 이보다 적으면 학습하지 않고 기본 자동 보정(+prior)만 쓴다
SHRINK = 5.0  # n 장일 때 학습한 delta 를 n/(n+SHRINK) 만큼만 믿는다
KNN_K = 5
KNN_WEIGHT = 0.5
LAMBDAS = (1.0, 10.0, 100.0)
EXTRA_MIN_COUNT = 3  # 전문 보정 항목은 이만큼의 편집에서 써야 배운다 (한두 번 해 본 것은 취향이 아니다)

TAG_MIN_EDITS = 10  # 편집이 이보다 적으면 태그를 시험하지 않는다
TAG_MIN_COUNT = 3  # 이 태그가 붙은(그리고 안 붙은) 편집이 이만큼은 있어야 배운다
TAG_LAMBDA = 2.0  # 태그 규제: 붙은 편집이 적은 태그일수록 덜 믿는다
TAG_GAIN = 0.03  # 색만 본 것보다 오차가 이 비율 넘게 줄어야 태그를 쓴다

# 사진의 주제를 알려 주는 태그 → 주제. 여러 개면 앞의 것이 이긴다 (풍경 속 인물은 인물 사진).
# indoor·night 처럼 주제를 알 수 없는 태그는 넣지 않는다.
PEOPLE = "people"
SUBJECTS = {
    "category:portrait": PEOPLE,
    "category:group": PEOPLE,
    "category:cosplay": PEOPLE,
    "category:landscape": "landscape",
    "category:cityscape": "landscape",
    "category:architecture": "landscape",
    "category:food": "food",
    "category:animal": "animal",
    "category:plant": "plant",
    "category:vehicle": "vehicle",
}
PEOPLE_KINDS = ("person:", "character:")  # 모델이나 캐릭터를 단 사진도 인물 사진이다

PRIORS = {
    # 피부를 밝고 맑게: Lightroom 피부 보정 튜토리얼들의 중간값. 피부는 주황·빨강 쪽 색이라 의상·배경 색은
    # 거의 그대로 두고 피부만 밝힐 수 있다. 노출 0.12 는 약 +0.25 EV (편집 화면의 "피부 밝게"와 같은 값).
    # 피부가 보이는 만큼만 (피부 화소 5% 이상이면 전부) 적용한다.
    "skin-bright": {
        "exposure": 0.12,
        "highlights": -0.2,
        "shadows": 0.2,
        "whites": 0.15,
        "texture": -0.1,
        "clarity": -0.1,
        "mixer.orange.saturation": -0.1,
        "mixer.orange.luminance": 0.15,
        "mixer.red.saturation": -0.1,
        "mixer.red.luminance": 0.05,
        "mixer.yellow.saturation": -0.1,
    },
}
SKIN_FULL = 0.05
_SKIN_IDX = features.NAMES.index("skin_frac")


class Model:
    def __init__(self, prior: str | None = None, extras=()):
        if prior and prior not in PRIORS:
            raise ValueError(f"unknown prior {prior!r} (choose from {', '.join(PRIORS)})")
        self.prior = prior
        self.outputs = [*color.KEYS, *extras]  # 배우는 값의 이름 (Y 의 열 순서)
        self.n = 0
        self.trained_at: str | None = None
        self.metrics: dict = {}
        self.tags_key = ""  # 학습 때의 태그 상태 (서버가 정한 값, 뜻은 모른다)
        self.mean = self.std = self.W = self.b = self.X = self.R = None
        self.lam = LAMBDAS[-1]
        # 태그: 이름, 학습 때 붙어 있던 비율, 태그마다 더할 값
        self.tags: list[str] = []
        self.tag_mean = np.zeros(0)
        self.V = np.zeros((0, len(self.outputs)))
        self.subjects: dict[str, int] = {}  # 주제 → 배운 편집 수
        self.parts: dict[str, Model] = {}  # 주제 → 그 주제의 편집으로만 배운 모델

    # ---------- 예측 ----------

    def pick(self, tags=()) -> "Model":
        """이 사진에 쓸 모델. 배운 적 없는 주제면 아무것도 배우지 않은 모델(기본 자동 보정)."""
        kind = subject(tags)
        if kind is None:
            return self
        if kind in self.parts:
            return self.parts[kind]
        if self.n >= MIN_SAMPLES and sum(self.subjects.values()) < MIN_SAMPLES:
            return self  # 태그를 쓰기 전에 한 편집뿐이라 주제를 가릴 수 없다
        return Model(self.prior if kind == PEOPLE else None)

    # ---------- 한 모델 ----------

    def prior_delta(self, feat: np.ndarray) -> dict[str, float]:
        if not self.prior:
            return {}
        weight = min(1.0, float(feat[_SKIN_IDX]) / SKIN_FULL)
        return {k: weight * v for k, v in PRIORS[self.prior].items()}

    def predict(self, feat: np.ndarray, tags=()) -> dict[str, float]:
        """항목 이름 → 기본 자동 보정에 더할 값."""
        prior = self.prior_delta(feat)
        if self.n < MIN_SAMPLES or self.W is None:
            return prior
        z = (feat - self.mean) / self.std
        learned = z @ self.W + self.b + _tag_row(tags, self.tags, self.tag_mean) @ self.V
        if self.X is not None and len(self.X):
            learned = learned + KNN_WEIGHT * _knn(self.X, self.R, z, KNN_K)
        s = self.n / (self.n + SHRINK)
        out = {k: (1 - s) * v for k, v in prior.items()}
        for k, v in zip(self.outputs, learned):
            out[k] = out.get(k, 0.0) + s * float(v)
        return out

    def predict_delta(self, feat: np.ndarray, tags=()) -> np.ndarray:
        """predict 를 outputs 순서의 벡터로."""
        d = self.predict(feat, tags)
        return np.array([d.get(k, 0.0) for k in self.outputs])

    def method(self) -> str:
        name = METHOD if self.n >= MIN_SAMPLES and self.W is not None else BASE_METHOD
        return f"{name}+{self.prior}" if self.prior else name

    def suggest(self, feat: np.ndarray, baseline: dict, tags=()) -> tuple[dict, dict]:
        """(기본 슬라이더 최종값, 전문 보정 값). 전문 보정의 범위는 서버가 확인한다."""
        m = self.pick(tags)
        d = m.predict(feat, tags)
        adjust = color.to_dict(color.to_vector(baseline) + color.to_vector(d))
        return adjust, {k: round(v, 4) for k, v in d.items() if k not in color.KEYS}

    # ---------- 학습 ----------

    def learn(self, X: np.ndarray, Y: np.ndarray, tags: list) -> "Model":
        """모든 편집으로 한 번, 편집이 충분한 주제마다 한 번씩 배운다. tags 는 편집마다 태그 이름 목록."""
        self._learn_one(X, Y, tags)
        kinds = [subject(row) for row in tags]
        self.subjects = {k: kinds.count(k) for k in sorted({k for k in kinds if k})}
        self.parts = {}
        for kind, count in self.subjects.items():
            if count < MIN_SAMPLES:
                continue
            # 주제를 모르는 편집은 버리지 않고 어느 주제에나 함께 쓴다
            rows = [i for i, k in enumerate(kinds) if k in (kind, None)]
            part = Model(self.prior if kind == PEOPLE else None, self.outputs[len(color.KEYS) :])
            self.parts[kind] = part._learn_one(X[rows], Y[rows], [tags[i] for i in rows])
        return self

    def _learn_one(self, X: np.ndarray, Y: np.ndarray, tags: list) -> "Model":
        """시험해 보고 나은 쪽(색만 / 색 + 태그)으로 배운다."""
        self.metrics = self.evaluate(X, Y)
        use = None
        if len(X) >= TAG_MIN_EDITS and _common_tags(tags):
            with_tags = self.evaluate(X, Y, tags)
            if with_tags["modelMae"] < self.metrics["modelMae"] * (1 - TAG_GAIN):
                self.metrics = {**with_tags, "colorMae": self.metrics["modelMae"]}
                use = tags
        return self.fit(X, Y, use)

    def fit(self, X: np.ndarray, Y: np.ndarray, tags: list | None = None) -> "Model":
        """X: (n, 특징 수), Y: (n, 출력 수) 사용자 최종값 - 기본 자동 보정값, 열은 outputs 순서. tags 를 주면 태그도 배운다."""
        self.n = len(X)
        self.trained_at = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
        if self.n < MIN_SAMPLES:
            self.W = None
            return self
        self.lam = _pick_lambda(X, Y) if self.n >= 10 else LAMBDAS[-1]
        self.tags = _common_tags(tags or [])
        T = np.zeros((self.n, 0))
        if self.tags:
            # 태그가 하나도 없는 편집은 "그 태그가 아님"이 아니라 "모름"이라 비율에서 뺀다
            self.tag_mean = np.mean([[t in row for t in self.tags] for row in tags if row], axis=0)
            T = np.array([_tag_row(row, self.tags, self.tag_mean) for row in tags])
        self.mean, self.std, self.W, self.b, self.V = _ridge(X, Y, self.lam, T)
        Z = (X - self.mean) / self.std
        self.X = Z
        self.R = Y - (Z @ self.W + self.b + T @ self.V)
        return self

    def evaluate(self, X: np.ndarray, Y: np.ndarray, tags: list | None = None) -> dict:
        """k-겹 교차 검증: 처음 보는 사진에서 기본 자동 보정과 이 모델 중 어느 쪽이 내 최종값에 가까운지.
        mae 는 슬라이더 값(-1~1) 평균 절대 오차. 화면의 -100~100 으로는 100 을 곱하면 된다."""
        n = len(X)
        if n < 6:
            return {}
        folds = min(5, n)
        weights = _output_weights(self.outputs)
        idx = np.arange(n)
        err_base, err_model = [], []
        for f in range(folds):
            test = idx[f::folds]
            train = np.setdiff1d(idx, test)
            m = Model(self.prior, self.outputs[len(color.KEYS) :]).fit(X[train], Y[train], tags and [tags[i] for i in train])
            for i in test:
                err_base.append(np.abs(Y[i]) @ weights)  # 기본 자동 보정 = delta 0
                err_model.append(np.abs(Y[i] - m.predict_delta(X[i], tags[i] if tags else ())) @ weights)
        return {
            "folds": folds,
            "baselineMae": round(float(np.mean(err_base)), 4),
            "modelMae": round(float(np.mean(err_model)), 4),
        }

    # ---------- 저장 ----------

    def to_json(self) -> dict:
        # 반올림하지 않는다. 흩어짐(std)이 아주 작은 특징이 있으면 읽은 뒤 추천이 달라진다
        arr = lambda a: None if a is None else np.asarray(a).tolist()  # noqa: E731
        return {
            "version": VERSION,
            "method": self.method(),
            "prior": self.prior,
            "n": self.n,
            "trainedAt": self.trained_at,
            "metrics": self.metrics,
            "outputs": self.outputs,
            "featureNames": features.NAMES,
            "lambda": self.lam,
            "mean": arr(self.mean),
            "std": arr(self.std),
            "W": arr(self.W),
            "b": arr(self.b),
            "X": arr(self.X),
            "R": arr(self.R),
            "tags": self.tags,
            "tagMean": arr(self.tag_mean),
            "V": arr(self.V),
            "tagsKey": self.tags_key,
            "subjects": self.subjects,
            "parts": {k: m.to_json() for k, m in self.parts.items()},
        }

    @classmethod
    def from_json(cls, data: dict, prior: str | None = None) -> "Model":
        m = cls(prior)
        if data.get("version") != VERSION or data.get("featureNames") != features.NAMES:
            return m  # 특징이 바뀐 옛 모델은 버리고 다시 학습한다
        m.outputs = list(data["outputs"])
        m.V = np.zeros((0, len(m.outputs)))
        m.n = int(data.get("n", 0))
        m.trained_at = data.get("trainedAt")
        m.metrics = data.get("metrics") or {}
        m.lam = float(data.get("lambda", LAMBDAS[-1]))
        get = lambda k: None if data.get(k) is None else np.asarray(data[k], dtype=np.float64)  # noqa: E731
        m.mean, m.std, m.W, m.b, m.X, m.R = (get(k) for k in ("mean", "std", "W", "b", "X", "R"))
        if data.get("tags"):
            m.tags, m.tag_mean, m.V = list(data["tags"]), get("tagMean"), get("V")
        m.tags_key = data.get("tagsKey") or ""
        m.subjects = dict(data.get("subjects") or {})
        m.parts = {k: cls.from_json(d, prior if k == PEOPLE else None) for k, d in (data.get("parts") or {}).items()}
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


def subject(tags) -> str | None:
    """태그로 본 사진의 주제. 알 수 없으면 None."""
    found = {SUBJECTS[t] for t in tags if t in SUBJECTS}
    if PEOPLE in found or any(t.startswith(PEOPLE_KINDS) for t in tags):
        return PEOPLE
    return next((k for k in SUBJECTS.values() if k in found), None)


def extras_to_learn(rows: list[dict], prior: str | None = None) -> list[str]:
    """배울 전문 보정 항목: 여러 편집에서 쓴 것 + 기본 성향이 건드리는 것(안 쓰는 사람이면 0 으로 돌아가게)."""
    count: dict[str, int] = {}
    for row in rows:
        for k, v in row.items():
            if v:
                count[k] = count.get(k, 0) + 1
    names = {k for k, c in count.items() if c >= EXTRA_MIN_COUNT}
    if prior:
        names |= set(PRIORS[prior])
    return sorted(names - set(color.KEYS))


def _output_weights(names: list[str]) -> np.ndarray:
    """오차를 평균 낼 때의 비중. 곡선 하나는 여러 점으로 나뉘어 있으므로 합쳐서 슬라이더 하나로 친다."""
    group = [k.rsplit(".", 1)[0] if k.startswith("curve.") else k for k in names]
    w = np.array([1.0 / group.count(g) for g in group])
    return w / w.sum()


def _common_tags(rows: list) -> list[str]:
    """배울 만큼 자주 나오는 태그. 거의 모든 사진에 붙은 태그는 가르는 데 쓸모가 없어 뺀다."""
    known = [set(row) for row in rows if row]
    count: dict[str, int] = {}
    for row in known:
        for t in row:
            count[t] = count.get(t, 0) + 1
    return sorted(t for t, c in count.items() if TAG_MIN_COUNT <= c <= len(known) - TAG_MIN_COUNT)


def _tag_row(row, names: list[str], mean: np.ndarray) -> np.ndarray:
    """태그 목록 → 평균을 뺀 0/1. 태그가 하나도 없으면(아직 분석 전 등) 0, 즉 색만으로 추천한다."""
    if not row or not names:
        return np.zeros(len(names))
    have = set(row)
    return np.array([float(t in have) for t in names]) - mean


def _ridge(X: np.ndarray, Y: np.ndarray, lam: float, T: np.ndarray | None = None):
    """T(태그)는 색 특징과 함께 풀되 규제를 따로 건다. 마지막 값이 태그 가중치다."""
    mean = X.mean(axis=0)
    std = X.std(axis=0)
    std[std < 1e-6] = 1.0
    Z = (X - mean) / std
    b = Y.mean(axis=0)
    k = Z.shape[1]
    A = Z if T is None else np.hstack([Z, T])
    penalty = np.full(A.shape[1], TAG_LAMBDA)
    penalty[:k] = lam
    W = np.linalg.solve(A.T @ A + np.diag(penalty), A.T @ (Y - b))
    return mean, std, W[:k], b, W[k:]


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
            mean, std, W, b, _ = _ridge(X[train], Y[train], lam)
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
