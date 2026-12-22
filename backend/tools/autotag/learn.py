"""직접 고친 태그를 배우는 작은 모델 (CLIP 위에 얹는 층, numpy 만 사용).

CLIP 자체는 바꾸지 않는다. 태그마다 CLIP 의 처음 판단(로짓)에 더할 보정값을
사진 특징(임베딩)의 로지스틱 회귀로 배운다:

    p = sigmoid(logit(CLIP 확률) + w · x + b)

  - 정답: 직접 단 분류 태그는 1, 지운 자동 태그는 0.
  - 기준점: 정답이 없는 사진·태그는 "CLIP 판단 그대로"를 약한 정답으로 쓴다.
    정답이 한쪽(예: 전부 코스프레)뿐이어도 모든 사진에 그 태그를 붙이지 않게 막아 준다.
  - 처음 보는 사진으로 나눠 시험(교차 검증)해서 CLIP 보다 나아진 태그만 쓴다.
"""

from __future__ import annotations

import datetime
import json
import os
from typing import Sequence

import numpy as np

VERSION = 1
MIN_LABELS = 4  # 태그 하나를 배우는 데 필요한 정답 수
MAX_DIMS = 128  # 특징을 줄여서 배울 차원 (적은 정답으로도 빠르고 안정적으로)
LAMBDAS = (0.03, 0.1, 0.3, 1.0)  # 규제 세기 후보. 교차 검증으로 고른다
ANCHOR_SHARE = 0.5  # 기준점 전체의 무게 = 정답 수 x 이 값
LOGIT_LIMIT = 4.0  # CLIP 이 아주 확신해도 정답으로 뒤집을 수 있게 하는 한계


def sigmoid(z):
    return 1.0 / (1.0 + np.exp(-np.clip(z, -30, 30)))


def logit(p):
    p = np.clip(np.asarray(p, dtype=np.float64), 1e-6, 1 - 1e-6)
    return np.clip(np.log(p / (1 - p)), -LOGIT_LIMIT, LOGIT_LIMIT)


def fit(x, offset, y, weight, lam: float):
    """가중 로지스틱 회귀 (뉴턴법). x 의 마지막 열은 상수다. y 는 0~1 사이 값도 된다."""

    def cost(beta):
        z = offset + x @ beta
        return weight @ (np.logaddexp(0, z) - y * z) + lam / 2 * beta @ beta

    beta = np.zeros(x.shape[1])
    current = cost(beta)
    for _ in range(50):
        p = sigmoid(offset + x @ beta)
        grad = x.T @ (weight * (p - y)) + lam * beta
        curve = weight * np.maximum(p * (1 - p), 1e-6)
        step = np.linalg.solve((x.T * curve) @ x + lam * np.eye(x.shape[1]), grad)
        # CLIP 이 확신한 태그를 뒤집을 때는 한 걸음이 너무 커서 튕겨 나갈 수 있다. 손실이 줄 때까지 줄인다.
        rate = 1.0
        while rate > 1e-6 and cost(beta - rate * step) > current - 1e-4 * rate * (grad @ step):
            rate /= 2
        if rate <= 1e-6:
            break
        beta = beta - rate * step
        previous, current = current, cost(beta)
        if previous - current < 1e-9:
            break
    return beta


def log_loss(p, y) -> float:
    p = np.clip(p, 1e-6, 1 - 1e-6)
    return float(-np.mean(y * np.log(p) + (1 - y) * np.log(1 - p)))


def folds_of(groups: Sequence[str], k: int = 5) -> np.ndarray:
    """같은 group(원본과 그 편집본)은 같은 묶음에 둔다. 거의 같은 사진으로 시험하지 않으려고."""
    order = {g: i for i, g in enumerate(sorted(set(groups)))}
    return np.array([order[g] % min(k, len(order)) for g in groups])


def learn_tag(x, offset, labels, groups):
    """태그 하나를 배운다. labels 는 사진마다 1, 0, 또는 nan(정답 없음).

    (beta 또는 None, 정답 사진들의 교차 검증 확률) 을 돌려준다. None 이면 CLIP 그대로가 낫다.
    """
    known = ~np.isnan(labels)
    n = int(known.sum())
    zero = sigmoid(offset)
    y = np.where(known, np.nan_to_num(labels), zero)
    anchors = len(labels) - n
    weight = np.where(known, 1.0, min(1.0, ANCHOR_SHARE * n / max(anchors, 1)))
    idx = np.flatnonzero(known)
    fold = folds_of([groups[i] for i in idx])
    if n < MIN_LABELS or fold.max() < 1:
        return None, zero[idx]

    best = (log_loss(zero[idx], y[idx]), None, zero[idx])
    for lam in LAMBDAS:
        held = np.empty(n)
        for f in range(fold.max() + 1):
            test_groups = {groups[i] for i in idx[fold == f]}
            train = np.array([g not in test_groups for g in groups])
            beta = fit(x[train], offset[train], y[train], weight[train], lam)
            rows = idx[fold == f]
            held[fold == f] = sigmoid(offset[rows] + x[rows] @ beta)
        loss = log_loss(held, y[idx])
        if loss < best[0]:
            best = (loss, lam, held)
    _, lam, held = best
    if lam is None:
        return None, held
    return fit(x, offset, y, weight, lam), held


def train(vectors, zero_shot, labels, groups, tags, probe, threshold: float = 0.5) -> dict:
    """모델(JSON 으로 저장할 dict)을 만든다.

    vectors: (사진, 차원) CLIP 특징. zero_shot, labels: (사진, 태그). labels 의 nan 은 정답 없음.
    probe: 어떤 CLIP 으로 배웠는지 알아보는 특징. 다른 CLIP 으로 바꾸면 이 모델을 쓰지 않는다.
    """
    vectors = np.asarray(vectors, dtype=np.float64)
    labels = np.asarray(labels, dtype=np.float64)
    offsets = logit(zero_shot)
    mean = vectors.mean(axis=0)
    centered = vectors - mean
    scale = float(np.linalg.norm(centered, axis=1).mean()) or 1.0
    _, _, axes = np.linalg.svd(centered / scale, full_matrices=False)
    axes = axes[:MAX_DIMS]
    x = np.hstack([centered / scale @ axes.T, np.ones((len(vectors), 1))])

    heads: dict[str, dict] = {}
    tested = before = after = 0
    for j, tag in enumerate(tags):
        known = ~np.isnan(labels[:, j])
        if known.sum() < MIN_LABELS:
            continue
        beta, held = learn_tag(x, offsets[:, j], labels[:, j], groups)
        truth = labels[known, j] == 1
        tested += int(known.sum())
        before += int(((sigmoid(offsets[known, j]) >= threshold) == truth).sum())
        after += int(((held >= threshold) == truth).sum())
        if beta is not None:
            heads[tag] = {"w": np.round(axes.T @ beta[:-1], 6).tolist(), "b": round(float(beta[-1]), 6)}
    return {
        "version": VERSION,
        "probe": np.round(np.asarray(probe, dtype=np.float64), 5).tolist(),
        "mean": np.round(mean, 6).tolist(),
        "scale": scale,
        "heads": heads,
        "labels": int((~np.isnan(labels)).sum()),
        "metrics": {"tested": tested, "before": before, "after": after},
        "trainedAt": datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z"),
    }


def usable(model: dict | None, probe) -> bool:
    """이 모델이 지금 쓰는 CLIP 으로 배운 것인지 확인한다."""
    if not model or model.get("version") != VERSION or len(model["probe"]) != len(probe):
        return False
    a, b = np.asarray(model["probe"]), np.asarray(probe)
    return float(a @ b / (np.linalg.norm(a) * np.linalg.norm(b))) > 0.999


def apply(model: dict, vector, zero_shot: dict[str, float]) -> dict[str, float]:
    """배운 태그의 새 확률만 돌려준다. 나머지 태그는 CLIP 결과를 그대로 쓰면 된다."""
    x = (np.asarray(vector, dtype=np.float64) - np.asarray(model["mean"])) / model["scale"]
    out = {}
    for tag, head in model["heads"].items():
        if tag in zero_shot:
            out[tag] = float(sigmoid(logit(zero_shot[tag]) + x @ np.asarray(head["w"]) + head["b"]))
    return out


def summary(model: dict | None) -> dict:
    """서버에 알려줄 학습 상태."""
    if not model:
        return {"labels": 0, "tags": [], "trainedAt": None}
    return {
        "labels": model["labels"],
        "tags": sorted(model["heads"]),
        "trainedAt": model["trainedAt"],
        "metrics": model["metrics"],
    }


def _replace(path: str, write) -> None:
    os.makedirs(os.path.dirname(os.path.abspath(path)), exist_ok=True)
    tmp = path + ".tmp"
    with open(tmp, "wb") as f:
        write(f)
    os.replace(tmp, path)


def save(path: str, model: dict) -> None:
    _replace(path, lambda f: f.write(json.dumps(model).encode("utf-8")))


def load(path: str) -> dict | None:
    try:
        with open(path, encoding="utf-8") as f:
            return json.load(f)
    except (OSError, ValueError):
        return None


def save_vectors(path: str, vectors: dict[str, np.ndarray]) -> None:
    keys = np.array(list(vectors), dtype=np.str_)
    values = np.stack(list(vectors.values())).astype(np.float32)
    _replace(path, lambda f: np.savez(f, keys=keys, values=values))


def load_vectors(path: str) -> dict[str, np.ndarray]:
    try:
        with np.load(path, allow_pickle=False) as z:
            return dict(zip(z["keys"].tolist(), z["values"]))
    except Exception:  # 없거나 깨졌으면 다시 계산하면 된다
        return {}
