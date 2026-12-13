// 목업 모드에서 사진 대신 쓰는 SVG 그림. 실제 서버 모드에서는 쓰지 않습니다.

type Scene = 'sea' | 'hills' | 'snow' | 'city' | 'blossom' | 'cake'

interface ScenePalette {
  skyTop: string
  skyBottom: string
  sun: string
  near: string
  far: string
}

function svg(body: string, p: ScenePalette): string {
  const doc = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 600" width="1600" height="1200">
<defs><linearGradient id="s" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${p.skyTop}"/><stop offset="1" stop-color="${p.skyBottom}"/></linearGradient></defs>
<rect width="800" height="600" fill="url(#s)"/>${body}</svg>`
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(doc)}`
}

export function sceneImage(scene: Scene, p: ScenePalette): string {
  switch (scene) {
    case 'sea':
      return svg(
        `<circle cx="560" cy="250" r="70" fill="${p.sun}"/>
<rect y="330" width="800" height="270" fill="${p.far}"/>
<path d="M0 380 Q100 365 200 380 T400 380 T600 380 T800 380 V600 H0Z" fill="${p.near}" opacity=".7"/>
<path d="M0 470 Q120 450 240 470 T480 470 T720 470 T960 470 V600 H0Z" fill="${p.near}"/>
<path d="M0 560 Q200 520 420 545 T800 520 V600 H0Z" fill="#efe2c4"/>`,
        p,
      )
    case 'hills':
      return svg(
        `<circle cx="220" cy="190" r="56" fill="${p.sun}"/>
<path d="M0 360 C160 270 300 300 420 340 S700 260 800 300 V600 H0Z" fill="${p.far}"/>
<path d="M0 450 C200 380 380 430 520 410 S760 380 800 400 V600 H0Z" fill="${p.near}"/>
<path d="M90 450 v-60 M90 395 l-22 30 h44z" stroke="#24412f" stroke-width="6" fill="#24412f"/>`,
        p,
      )
    case 'snow': {
      let flakes = ''
      for (let i = 0; i < 70; i++) {
        const x = (i * 131) % 800
        const y = (i * 89) % 560
        const r = 2 + (i % 4)
        flakes += `<circle cx="${x}" cy="${y}" r="${r}" fill="#fff" opacity=".85"/>`
      }
      return svg(
        `<path d="M0 420 C200 360 420 400 800 350 V600 H0Z" fill="${p.far}"/>
<path d="M0 500 C260 450 520 490 800 460 V600 H0Z" fill="${p.near}"/>
<path d="M560 470 l40 -90 l40 90z" fill="#3d5a4c"/><rect x="594" y="470" width="12" height="20" fill="#5b4636"/>${flakes}`,
        p,
      )
    }
    case 'city': {
      let blocks = ''
      const widths = [70, 50, 90, 60, 80, 55, 100, 65, 75]
      let x = 0
      widths.forEach((w, i) => {
        const h = 160 + ((i * 53) % 170)
        blocks += `<rect x="${x}" y="${600 - h}" width="${w}" height="${h}" fill="${i % 2 ? p.near : p.far}"/>`
        for (let wy = 600 - h + 20; wy < 580; wy += 30) {
          if ((wy + i) % 3)
            blocks += `<rect x="${x + 12}" y="${wy}" width="10" height="12" fill="${p.sun}" opacity=".8"/>`
        }
        x += w + 6
      })
      return svg(`<circle cx="650" cy="120" r="40" fill="#f4f1e0"/>${blocks}`, p)
    }
    case 'blossom': {
      let petals = ''
      for (let i = 0; i < 46; i++) {
        const x = (i * 97) % 820
        const y = 60 + ((i * 61) % 260)
        petals += `<circle cx="${x}" cy="${y}" r="${18 + (i % 5) * 6}" fill="${p.sun}" opacity=".75"/>`
      }
      return svg(
        `<path d="M0 600 L320 330 L360 330 L120 600Z" fill="${p.far}"/>
<path d="M800 600 L470 330 L430 330 L680 600Z" fill="${p.far}"/>
<path d="M120 600 L360 330 L430 330 L680 600Z" fill="#d8cfc4"/>${petals}`,
        p,
      )
    }
    case 'cake':
      return svg(
        `<rect y="430" width="800" height="170" fill="${p.far}"/>
<ellipse cx="400" cy="440" rx="230" ry="40" fill="#f4f4f4"/>
<rect x="250" y="300" width="300" height="140" fill="${p.near}"/>
<ellipse cx="400" cy="300" rx="150" ry="30" fill="#fbe9ef"/>
<path d="M250 340 q37 30 75 0 t75 0 t75 0 t75 0" stroke="#fbe9ef" stroke-width="14" fill="none"/>
<rect x="330" y="220" width="10" height="70" fill="#7fb4e0"/><rect x="395" y="210" width="10" height="80" fill="#f2c94c"/><rect x="460" y="220" width="10" height="70" fill="#9bd19b"/>
<ellipse cx="335" cy="210" rx="7" ry="12" fill="${p.sun}"/><ellipse cx="400" cy="198" rx="7" ry="12" fill="${p.sun}"/><ellipse cx="465" cy="210" rx="7" ry="12" fill="${p.sun}"/>`,
        p,
      )
  }
}

/** 장면 그림의 비율을 바꿉니다 (가운데를 기준으로 잘라 채움). 공개 갤러리 목업에 여러 비율이 필요해서 씁니다. */
export function resizeScene(url: string, [width, height]: readonly [number, number]): string {
  const prefix = 'data:image/svg+xml;charset=utf-8,'
  if (!url.startsWith(prefix)) return url
  const doc = decodeURIComponent(url.slice(prefix.length)).replace(
    'width="1600" height="1200"',
    `width="${width}" height="${height}" preserveAspectRatio="xMidYMid slice"`,
  )
  return prefix + encodeURIComponent(doc)
}
