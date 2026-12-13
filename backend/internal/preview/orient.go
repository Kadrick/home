package preview

import "image"

// orientation 은 EXIF Orientation 값(1~8)이다. 카메라를 세워 찍으면 픽셀은 눕혀 저장하고
// 이 값으로 "이만큼 돌려서 보라"고 적어 둔다. 파생본에는 EXIF 를 넣지 않으므로 픽셀을 직접 돌린다.
//
//	1: 그대로        2: 좌우 뒤집기     3: 180° 회전     4: 상하 뒤집기
//	5: 대각선 뒤집기  6: 시계 방향 90°  7: 반대 대각선    8: 반시계 방향 90°
type orientation int

func (o orientation) valid() bool { return o >= 1 && o <= 8 }

// swapsAxes 는 가로·세로가 바뀌는 방향인지 알려준다.
func (o orientation) swapsAxes() bool { return o >= 5 && o <= 8 }

// apply 는 src 를 바로 선 모습으로 바꾼 새 이미지를 돌려준다 (1 이면 src 그대로).
func (o orientation) apply(src *image.RGBA) *image.RGBA {
	if !o.valid() || o == 1 {
		return src
	}
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := sw, sh
	if o.swapsAxes() {
		dw, dh = sh, sw
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for sy := range sh {
		row := src.Pix[sy*src.Stride:]
		for sx := range sw {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = sw-1-sx, sy
			case 3:
				dx, dy = sw-1-sx, sh-1-sy
			case 4:
				dx, dy = sx, sh-1-sy
			case 5:
				dx, dy = sy, sx
			case 6:
				dx, dy = sh-1-sy, sx
			case 7:
				dx, dy = sh-1-sy, sw-1-sx
			case 8:
				dx, dy = sy, sw-1-sx
			}
			copy(dst.Pix[dy*dst.Stride+dx*4:dy*dst.Stride+dx*4+4], row[sx*4:sx*4+4])
		}
	}
	return dst
}
