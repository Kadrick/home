"""사진 한 장에서 모델 입력(특징 벡터)을 뽑는다.

딥러닝 인코더 없이 색·밝기 통계만 쓴다. 문헌(Distort-and-Recover, CVPR 2018)에서도 전역 보정
값을 맞히는 데는 밝기·색 히스토그램 특징이 가장 크게 도왔고, 이 정도면 CPU 로 한 장에 수십 ms 다.
특징은 "기본 자동 보정(auto-levels)을 적용한 뒤의 사진"에서 뽑는다. 그래야 모델이
"자동 보정 결과를 사용자가 어떻게 더 고치는지"를 배운다.
"""

from __future__ import annotations

import numpy as np
from PIL import Image

import color

MAX_SIDE = 256

NAMES = (
    [f"lum_p{p}" for p in (1, 5, 25, 50, 75, 95, 99)]
    + ["clip_low", "clip_high", "mean_r", "mean_g", "mean_b", "lum_std"]
    + ["chroma_mean", "chroma_p90", "warm_ratio", "green_tint"]
    + ["skin_frac", "skin_lum", "skin_chroma", "skin_warm"]
    + [f"base_{k}" for k in color.KEYS]
)


def load(path: str) -> np.ndarray:
    """사진을 긴 변 MAX_SIDE 이하로 줄여 0~1 RGB 배열로 읽는다."""
    with Image.open(path) as im:
        im.draft("RGB", (MAX_SIDE * 2, MAX_SIDE * 2))  # JPEG 는 디코딩 단계에서 줄여 빨리 읽는다
        im = im.convert("RGB")
        im.thumbnail((MAX_SIDE, MAX_SIDE))
        return np.asarray(im, dtype=np.float64) / 255.0


def skin_mask(rgb: np.ndarray) -> np.ndarray:
    """피부색 화소: YCbCr 범위(흔히 쓰는 Cb 77~127, Cr 133~173) + 빨강 > 초록 > 파랑.
    회색·베이지 배경이 덜 걸리게 R-B 차이도 본다. 정확하진 않지만 비율·평균엔 충분하다."""
    r, g, b = rgb[..., 0] * 255, rgb[..., 1] * 255, rgb[..., 2] * 255
    cb = 128 - 0.168736 * r - 0.331264 * g + 0.5 * b
    cr = 128 + 0.5 * r - 0.418688 * g - 0.081312 * b
    y = 0.299 * r + 0.587 * g + 0.114 * b
    order = (r > g) & (g > b) & (r - b > 15)
    return (cb >= 77) & (cb <= 127) & (cr >= 133) & (cr <= 173) & (y > 40) & order


def _warm(r: float, b: float) -> float:
    return (r - b) / (r + b) if r + b > 1e-6 else 0.0


def extract(rgb: np.ndarray, baseline: dict) -> np.ndarray:
    """rgb: 원본(줄인 것), baseline: 기본 자동 보정 값. 길이 len(NAMES) 의 벡터를 돌려준다."""
    img = color.apply(baseline, rgb.reshape(-1, 3))
    lum = img @ np.array([0.2126, 0.7152, 0.0722])
    chroma = img.max(axis=1) - img.min(axis=1)
    mean = img.mean(axis=0)
    skin = skin_mask(img)
    if skin.any():
        s = img[skin]
        s_mean = s.mean(axis=0)
        skin_vals = [skin.mean(), float(lum[skin].mean()), float(chroma[skin].mean()), _warm(s_mean[0], s_mean[2])]
    else:  # 피부가 없으면 전체 값으로 채워 모델이 0 과 헷갈리지 않게
        skin_vals = [0.0, float(lum.mean()), float(chroma.mean()), _warm(mean[0], mean[2])]
    vec = (
        list(np.percentile(lum, [1, 5, 25, 50, 75, 95, 99]))
        + [float((lum < 0.02).mean()), float((lum > 0.98).mean())]
        + list(mean)
        + [float(lum.std())]
        + [float(chroma.mean()), float(np.percentile(chroma, 90))]
        + [_warm(mean[0], mean[2]), float(mean[1] - (mean[0] + mean[2]) / 2)]
        + skin_vals
        + list(color.to_vector(baseline))
    )
    return np.array(vec, dtype=np.float64)


def from_file(path: str, baseline: dict) -> np.ndarray:
    return extract(load(path), baseline)
