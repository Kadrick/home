import react from '@vitejs/plugin-react'
import type { Plugin } from 'vite'
import { defineConfig } from 'vitest/config'

// @fontsource CSS 는 woff2 와 woff 를 함께 적어 둡니다. 지금 쓰는 브라우저는 모두 woff2 를 읽으므로
// woff 를 빼서 빌드 결과(파일 수와 크기)를 절반으로 줄입니다. Go 바이너리에 넣을 때도 가벼워집니다.
function woff2Only(): Plugin {
  return {
    name: 'woff2-only',
    enforce: 'pre',
    transform(code, id) {
      if (!id.includes('@fontsource') || !id.endsWith('.css')) return null
      return code.replace(/,\s*url\([^)]+\.woff\) format\(['"]woff['"]\)/g, '')
    },
  }
}

// 미리보기 빌드(claude.ai 아티팩트 등 정적 호스팅용)는 수백 개의 한글 폰트 조각 대신
// Google Fonts 스타일시트를 씁니다. 실제 서버용 빌드는 폰트를 직접 포함해서 인터넷 없이도 동작합니다.
function previewFonts(): Plugin {
  const empty = '\0empty-font.css'
  return {
    name: 'preview-fonts',
    enforce: 'pre',
    resolveId(source) {
      return source.startsWith('@fontsource/') ? empty : null
    },
    load(id) {
      return id === empty ? '' : null
    },
    transformIndexHtml() {
      return [
        {
          tag: 'link',
          attrs: {
            rel: 'stylesheet',
            href: 'https://fonts.googleapis.com/css2?family=IBM+Plex+Sans+KR:wght@400;500;700&family=Nanum+Pen+Script&display=swap',
          },
          injectTo: 'head',
        },
        {
          tag: 'meta',
          attrs: {
            name: 'claude:search',
            content:
              '집 미디어 서버의 웹 화면 미리보기입니다. 예시 사진, 영상, 오디오가 담긴 보관함을 둘러보고, 파일을 끌어다 놓아 올리는 흐름과 상세 보기 화면을 직접 눌러볼 수 있습니다. 밝은 라이트 테이블 위에 어두운 슬라이드 마운트로 미디어를 늘어놓은 모습이며, 서버 없이 브라우저 안의 예시 데이터로 동작합니다.',
          },
          injectTo: 'head',
        },
      ]
    },
  }
}

// 모드
// - development (npm run dev): 실제 Go 서버(/api)를 프록시로 사용
// - mock (npm run dev:mock): 서버 없이 브라우저 안의 목업 데이터로 화면 확인
// - preview (npm run build:preview): 목업 + 해시 라우터로 만든 정적 미리보기 빌드
export default defineConfig(({ mode }) => ({
  plugins: [mode === 'preview' ? previewFonts() : woff2Only(), react()],
  base: mode === 'preview' ? './' : '/',
  server: {
    proxy:
      mode === 'mock'
        ? undefined
        : {
            '/api': {
              target: process.env.API_TARGET ?? 'http://localhost:8080',
              changeOrigin: true,
            },
          },
  },
  test: {
    environment: 'node',
  },
}))
