// Package webui 는 웹(React) 빌드 결과를 바이너리에 내장해 서빙한다.
//
// 웹 빌드(web/dist)를 이 패키지의 dist 폴더로 복사한 뒤 빌드하면 된다:
//
//	go generate ./internal/webui   # ../web 에서 npm run build 후 dist 복사
//	go build ./cmd/server
//
// dist 가 비어 있으면(웹을 빌드하지 않았으면) API 만 동작하고 화면에는 안내 문구가 나온다.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:generate go run ../../tools/syncweb

//go:embed all:dist
var embedded embed.FS

// Dist 는 내장된 웹 빌드 결과다.
func Dist() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}

const notBuiltPage = `<!doctype html>
<html lang="ko"><meta charset="utf-8"><title>Home Media Server</title>
<body style="font-family:sans-serif;max-width:40rem;margin:4rem auto">
<h1>웹 화면이 아직 빌드되지 않았습니다</h1>
<p>API 서버는 실행 중입니다 (<a href="/api/health">/api/health</a>).</p>
<p>backend 폴더에서 <code>go generate ./internal/webui</code> 를 실행한 뒤 다시 빌드하세요.</p>
</body></html>`

// ShareTargetPath 는 웹 앱 manifest 의 share_target.action 과 같아야 한다.
const ShareTargetPath = "/share-target"

// Handler 는 정적 파일을 서빙하고, 없는 화면 경로(/upload, /media/{id} 등)에는
// index.html 을 돌려주는 SPA fallback 핸들러다.
func Handler(dist fs.FS) http.Handler {
	files := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == ShareTargetPath {
			// 휴대폰 공유 메뉴의 POST 는 원래 서비스 워커가 가로챈다. 서비스 워커가 아직 없거나
			// (첫 실행, http 접속) 꺼져 있어 여기까지 왔다면 파일은 받지 않고 올리기 화면으로 보낸다.
			http.Redirect(w, r, "/upload?shared=unavailable", http.StatusSeeOther)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")

		if hidden(name) {
			http.NotFound(w, r)
			return
		}
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(dist, name); err == nil && !info.IsDir() {
				switch {
				case strings.HasPrefix(name, "assets/"):
					// Vite 는 assets 파일 이름에 해시를 붙이므로 오래 캐시해도 된다.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				case name == "sw.js" || name == "manifest.webmanifest":
					// 서비스 워커와 앱 정보는 이름이 바뀌지 않으므로 늘 새로 확인하게 해서 업데이트가 바로 퍼지게 한다.
					w.Header().Set("Cache-Control", "no-cache")
				}
				if path.Ext(name) == ".webmanifest" {
					w.Header().Set("Content-Type", "application/manifest+json")
				}
				files.ServeHTTP(w, r)
				return
			}
			// 확장자가 있는 경로(예: /assets/x.js)가 없으면 index.html 대신 404.
			if path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		serveIndex(w, r, dist)
	})
}

func serveIndex(w http.ResponseWriter, r *http.Request, dist fs.FS) {
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	index, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			w.Write([]byte(notBuiltPage))
		}
		return
	}
	http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(string(index)))
}

// hidden 은 . 으로 시작하는 경로 조각(.gitkeep 등)이 있는지 본다.
func hidden(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}
