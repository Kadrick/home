"""테스트용 가짜 사진 만들기."""

import numpy as np
from PIL import Image


def photo(path: str, brightness: float, skin: float = 0.0, seed: int = 0, size=(96, 64), noise: float = 0.03) -> str:
    """brightness(0~1) 근처의 회색 잡음 사진 (잡음은 실제 사진처럼 주로 밝기 쪽). skin 비율만큼 왼쪽에 피부색 띠를 넣는다."""
    rng = np.random.default_rng(seed)
    h, w = size[1], size[0]
    img = np.clip(brightness + rng.normal(0, noise, (h, w, 1)) + rng.normal(0, 0.01, (h, w, 3)), 0, 1)
    cols = int(w * skin)
    if cols:
        img[:, :cols] = np.array([224, 172, 140]) / 255 * (0.6 + 0.6 * brightness)
    Image.fromarray((np.clip(img, 0, 1) * 255).astype(np.uint8)).save(path)
    return path
