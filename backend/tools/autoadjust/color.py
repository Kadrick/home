"""색 보정 계산식 (밝기·대비·채도·색온도 → 3x3 행렬 + 더할 값).

서버(backend/internal/imageedit/recipe.go 의 Adjust.Matrix)와 웹(web/src/lib/edit/colorMatrix.ts)과
똑같아야 한다. 모델은 이 식으로 "기본 자동 보정을 적용한 사진"을 만들어 보고 특징을 뽑기 때문이다.
바꿀 때는 세 곳의 공용 테스트 값(test_color.py, imageedit_test.go, colorMatrix.test.ts)을 함께 바꾼다.
"""

from __future__ import annotations

import numpy as np

KEYS = ("brightness", "contrast", "saturation", "warmth")
"""슬라이더 순서. 모델의 입력·출력 벡터도 이 순서다."""

WARMTH_GAIN = 0.2
BRIGHTNESS_GAIN = 0.5


def to_vector(adjust: dict | None) -> np.ndarray:
    adjust = adjust or {}
    return np.array([float(adjust.get(k, 0.0)) for k in KEYS], dtype=np.float64)


def to_dict(vec) -> dict:
    out = {}
    for k, v in zip(KEYS, vec):
        v = round(float(min(1.0, max(-1.0, v))), 3)
        out[k] = 0.0 if v == 0 else v  # -0 대신 0
    return out


def matrix(adjust: dict) -> tuple[np.ndarray, np.ndarray]:
    """색온도(채널별 배율) → 밝기(곱) → 대비(0.5 기준) → 채도(CSS saturate 식) 를 하나로 합친다."""
    b, c, s, w = to_vector(adjust)
    gain = np.array([1 + WARMTH_GAIN * w, 1.0, 1 - WARMTH_GAIN * w])
    m = 1 + BRIGHTNESS_GAIN * b
    k = 1 + c
    sv = 1 + s
    sat = np.array(
        [
            [0.213 + 0.787 * sv, 0.715 - 0.715 * sv, 0.072 - 0.072 * sv],
            [0.213 - 0.213 * sv, 0.715 + 0.285 * sv, 0.072 - 0.072 * sv],
            [0.213 - 0.213 * sv, 0.715 - 0.715 * sv, 0.072 + 0.928 * sv],
        ]
    )
    mat = k * m * sat * gain[np.newaxis, :]
    offset = np.full(3, 0.5 * (1 - k))
    return mat, offset


def apply(adjust: dict, rgb: np.ndarray) -> np.ndarray:
    """0~1 RGB 배열(..., 3)에 보정을 적용한다. 결과는 0~1 로 자른다."""
    mat, offset = matrix(adjust)
    out = rgb @ mat.T + offset
    return np.clip(out, 0.0, 1.0)
