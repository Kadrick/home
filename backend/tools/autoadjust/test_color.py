import unittest

import numpy as np

import color


class ColorTest(unittest.TestCase):
    def test_shared_vector(self):
        # 서버(imageedit_test.go TestMatrixSharedVector)·웹(colorMatrix.test.ts)과 같은 값.
        # 한쪽 식만 바뀌면 이 테스트가 깨져서, 모델이 학습하는 색과 실제 편집 색이 어긋나는 걸 막는다.
        a = {"brightness": 0.2, "contrast": 0.3, "saturation": -0.4, "warmth": 0.5}
        got = color.apply(a, np.array([0.2, 0.5, 0.8]))
        np.testing.assert_allclose(got, [0.299706, 0.539946, 0.728706], atol=1e-6)

    def test_clamp(self):
        got = color.apply({"brightness": 1, "contrast": 1}, np.array([0.9, 0.05, 0.5]))
        self.assertEqual(got[0], 1.0)
        self.assertEqual(got[1], 0.0)

    def test_zero_is_identity(self):
        rgb = np.random.default_rng(1).random((10, 3))
        np.testing.assert_allclose(color.apply({}, rgb), rgb, atol=1e-12)

    def test_dict_roundtrip_clamps_and_rounds(self):
        d = color.to_dict([0.12345, -2, 0, -0.0001])
        self.assertEqual(d, {"brightness": 0.123, "contrast": -1.0, "saturation": 0.0, "warmth": 0.0})


if __name__ == "__main__":
    unittest.main()
