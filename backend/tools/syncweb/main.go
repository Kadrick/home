// syncweb 은 웹을 빌드하고 결과(web/dist)를 backend/internal/webui/dist 로 복사한다.
// Windows/Linux/macOS 어디서나 같은 명령으로 돌도록 셸 스크립트 대신 Go 로 작성했다.
//
// 사용 (backend 폴더에서): go generate ./internal/webui
// 웹 빌드를 건너뛰고 복사만 하려면: SYNCWEB_SKIP_BUILD=1 go generate ./internal/webui
package main

import (
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func main() {
	log.SetFlags(0)
	// go generate 는 //go:generate 가 있는 패키지 폴더(internal/webui)에서 실행된다.
	webDir, err := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	if err != nil {
		log.Fatal(err)
	}
	src := filepath.Join(webDir, "dist")
	dst, err := filepath.Abs("dist")
	if err != nil {
		log.Fatal(err)
	}

	if os.Getenv("SYNCWEB_SKIP_BUILD") == "" {
		npm := "npm"
		if runtime.GOOS == "windows" {
			npm = "npm.cmd"
		}
		for _, args := range [][]string{{"ci"}, {"run", "build"}} {
			cmd := exec.Command(npm, args...)
			cmd.Dir = webDir
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				log.Fatalf("npm %v: %v", args, err)
			}
		}
	}

	if _, err := os.Stat(filepath.Join(src, "index.html")); err != nil {
		log.Fatalf("웹 빌드 결과가 없습니다: %s", src)
	}
	if err := clean(dst); err != nil {
		log.Fatal(err)
	}
	n, err := copyTree(src, dst)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("syncweb: %d files copied to %s\n", n, dst)
}

// clean 은 dst 안의 이전 빌드 결과를 지운다 (.gitkeep 은 남긴다).
func clean(dst string) error {
	entries, err := os.ReadDir(dst)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() == ".gitkeep" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func copyTree(src, dst string) (int, error) {
	n := 0
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		n++
		return copyFile(p, target)
	})
	return n, err
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
