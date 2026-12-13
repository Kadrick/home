import react from '@vitejs/plugin-react'
import type { Plugin } from 'vite'
import { defineConfig } from 'vitest/config'

// 미리보기 빌드(claude.ai 아티팩트 등 정적 호스팅용)는 수백 개의 한글 폰트 조각 대신
// CDN(jsDelivr)의 같은 @fontsource 스타일시트를 씁니다. 실제 서버용 빌드는 폰트를 직접 포함해서 인터넷 없이도 동작합니다.
function previewFonts(): Plugin {
  const empty = '\0empty-font.css'
  return {
    name: 'preview-fonts',
    enforce: 'pre',
    resolveId(source) {
      return source.startsWith('@fontsource') ? empty : null
    },
    load(id) {
      return id === empty ? '' : null
    },
    transformIndexHtml() {
      return [
        ...[
          'https://cdn.jsdelivr.net/npm/@fontsource-variable/pretendard@5.2.2/dynamic-subset.css',
          'https://cdn.jsdelivr.net/npm/@fontsource-variable/hahmlet@5.3.1/index.css',
        ].map((href) => ({
          tag: 'link',
          attrs: { rel: 'stylesheet', href },
          injectTo: 'head' as const,
        })),
        {
          tag: 'meta',
          attrs: {
            name: 'claude:search',
            content:
              '집 미디어 서버의 웹 화면 미리보기입니다. 예시 사진, 영상, 오디오가 담긴 보관함을 둘러보고, 파일을 끌어다 놓아 올리는 흐름과 상세 보기 화면을 직접 눌러볼 수 있습니다. 어두운 화면에 올린 날짜별로 사진과 영상을 격자나 목록으로 정리한 개인 보관함 모습이며, 서버 없이 브라우저 안의 예시 데이터로 동작합니다.',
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
  plugins: [...(mode === 'preview' ? [previewFonts()] : []), react()],
  base: mode === 'preview' ? './' : '/',
  build: {
    target: 'es2022',
    // 미리보기 페이지는 미디어를 data: 주소로만 불러올 수 있어서 목업 샘플 파일을 JS 안에 넣습니다.
    assetsInlineLimit:
      mode === 'preview'
        ? (file: string) => (file.includes('mock-assets') ? true : undefined)
        : undefined,
  },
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
    // 기본은 node, 화면 테스트(.test.tsx)는 파일 맨 위 주석으로 jsdom 을 씁니다.
    environment: 'node',
    setupFiles: ['./src/test/setup.ts'],
  },
}))
