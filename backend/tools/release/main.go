// release 는 main 의 커밋 하나로 OS 별 실행 파일과 update.json 을 만든다.
// .github/workflows/release.yml 이 부르고, 서버의 업데이트 기능(internal/update)이 그 결과를 읽는다.
// 웹 화면은 먼저 internal/webui/dist 에 들어가 있어야 한다 (./dev.sh build).
//
//	go run ./tools/release --build 12 --out ../release
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Kadrick/home/backend/internal/update"
)

// defaultPlatforms 는 docs/deployment.md 의 릴리스 대상과 같다.
const defaultPlatforms = "windows/amd64,linux/amd64,linux/arm64,darwin/amd64,darwin/arm64"

// maxChanges 는 update.json 에 넣을 최근 커밋 수다.
const maxChanges = 50

func main() {
	build := flag.Int("build", 0, "build number")
	out := flag.String("out", "", "output folder")
	platforms := flag.String("platforms", defaultPlatforms, "GOOS/GOARCH list")
	ldflags := flag.String("ldflags", "", "extra linker flags")
	flag.Parse()
	if *build < 1 || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := release(context.Background(), *build, *out, strings.Split(*platforms, ","), *ldflags); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func release(ctx context.Context, build int, out string, platforms []string, ldflags string) error {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	log, err := exec.CommandContext(ctx, "git", "log", "-n", fmt.Sprint(maxChanges), "--format=%H%x09%cI%x09%s").Output()
	if err != nil {
		return fmt.Errorf("git log: %w", err)
	}
	changes, err := parseLog(string(log))
	if err != nil {
		return err
	}
	m := update.Manifest{
		Version: fmt.Sprintf("build-%d", build), Commit: changes[0].Commit, Time: changes[0].Time,
		Changes: changes, Assets: map[string]update.Asset{},
	}
	for _, p := range platforms {
		goos, goarch, ok := strings.Cut(p, "/")
		if !ok {
			return fmt.Errorf("bad platform %q", p)
		}
		name := assetName(goos, goarch)
		path := filepath.Join(out, name)
		fmt.Println("build", name)
		cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-buildvcs=true",
			"-ldflags", strings.TrimSpace("-s -w -X main.version="+m.Version+" "+ldflags), "-o", path, "./cmd/server")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("build %s: %w", p, err)
		}
		a, err := describe(path)
		if err != nil {
			return err
		}
		m.Assets[p] = a
	}
	if err := m.Validate(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, update.ManifestName), b, 0o644)
}

func assetName(goos, goarch string) string {
	name := "home-" + goos + "-" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

func parseLog(s string) ([]update.Change, error) {
	var out []update.Change
	for line := range strings.Lines(s) {
		f := strings.SplitN(strings.TrimRight(line, "\r\n"), "\t", 3)
		if len(f) != 3 {
			return nil, fmt.Errorf("git log: unexpected line %q", line)
		}
		t, err := time.Parse(time.RFC3339, f[1])
		if err != nil {
			return nil, err
		}
		out = append(out, update.Change{Commit: f[0], Title: f[2], Time: t})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("git log: no commits")
	}
	return out, nil
}

func describe(path string) (update.Asset, error) {
	f, err := os.Open(path)
	if err != nil {
		return update.Asset{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return update.Asset{Name: filepath.Base(path), Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, err
}
