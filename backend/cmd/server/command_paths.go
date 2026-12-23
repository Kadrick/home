package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/config"
)

// commandKeys 는 서버가 띄우는 외부 프로그램(Python 분석기·학습기) 명령을 담은 설정이다.
//
// 서비스는 내 계정이 아니라 시스템 계정(LocalSystem)으로, 현재 폴더 C:\Windows\System32 에서 실행된다.
// 그래서 터미널에서는 되던 "py backend/tools/x.py" 가 서비스에서는
//   - python/py 를 못 찾거나 (내 계정 PATH·내 계정에만 설치한 Python 이 안 보임)
//   - 스크립트 상대 경로가 엉뚱한 곳을 가리킨다.
//
// 이를 두 단계로 막는다.
//  1. 설정할 때(config set, service install, 내 계정 터미널): 프로그램과 스크립트를 절대 경로로 바꿔 저장한다.
//  2. 서비스가 시작할 때: 그래도 프로그램을 못 찾으면 Python 설치 위치를 뒤져 찾는다.
var commandKeys = []string{"AUTOTAG_COMMAND", "AUTOADJUST_COMMAND", "CUTOUT_COMMAND"}

// pathResolver 는 명령 경로를 풀 때 쓰는 바깥 의존성이다. 테스트에서 바꿔 끼운다.
type pathResolver struct {
	cwd      string
	lookPath func(string) (string, error)
	// pythonExe 는 python/py 같은 실행기가 실제로 실행하는 python.exe 경로를 알려준다.
	// (Windows 의 py 실행기는 내 계정 설정을 보고 Python 을 고르므로, 서비스에서는 다른 Python 을 고르거나 못 찾을 수 있다)
	pythonExe func(prog string) (string, error)
	exists    func(string) bool
}

func defaultResolver() pathResolver {
	wd, _ := os.Getwd()
	return pathResolver{cwd: wd, lookPath: exec.LookPath, pythonExe: probePython, exists: fileExists}
}

// probePython 은 실행기를 실제로 띄워 sys.executable 을 묻는다.
func probePython(prog string) (string, error) {
	out, err := exec.Command(prog, "-c", "import sys; print(sys.executable)").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func isPythonLauncher(prog string) bool {
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(prog), filepath.Ext(prog)))
	return base == "py" || base == "python" || base == "python3"
}

// normalizeCommand 는 명령의 프로그램과 상대 경로 인자를 절대 경로로 바꾼다.
// 못 바꾸는 부분은 그대로 둔다 (서비스 시작 때 한 번 더 찾는다). 경로는 / 로 쓴다.
func normalizeCommand(s string, r pathResolver) (string, error) {
	args, err := autotag.SplitCommand(s)
	if err != nil || len(args) == 0 {
		return s, err
	}
	prog := args[0]
	switch {
	case isPythonLauncher(prog) && !strings.ContainsAny(prog, `/\`):
		if exe, err := r.pythonExe(prog); err == nil && filepath.IsAbs(exe) {
			prog = exe
		} else if p, err := r.lookPath(prog); err == nil {
			prog = p
		}
	case filepath.IsAbs(prog):
	case strings.ContainsAny(prog, `/\`):
		if p := filepath.Join(r.cwd, prog); r.exists(p) {
			prog = p
		}
	default:
		if p, err := r.lookPath(prog); err == nil {
			prog = p
		}
	}
	out := []string{prog}
	for _, a := range args[1:] {
		if !filepath.IsAbs(a) && !strings.HasPrefix(a, "-") && (strings.ContainsAny(a, `/\`) || strings.Contains(a, ".")) {
			if p := filepath.Join(r.cwd, a); r.exists(p) {
				a = p
			}
		}
		out = append(out, a)
	}
	return joinCommand(out), nil
}

// joinCommand 는 SplitCommand 가 다시 같은 인자로 나눌 수 있게 합친다.
func joinCommand(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		a = filepath.ToSlash(a)
		if strings.ContainsAny(a, " \t") {
			a = `"` + a + `"`
		}
		parts[i] = a
	}
	return strings.Join(parts, " ")
}

// normalizeCommandUpdates 는 config set 에 들어온 명령 값을 절대 경로로 바꾼다. 바뀐 키만 돌려준다.
func normalizeCommandUpdates(updates map[string]string, r pathResolver) (map[string]string, error) {
	changed := map[string]string{}
	for _, k := range commandKeys {
		v, ok := updates[k]
		if !ok || v == "" {
			continue
		}
		n, err := normalizeCommand(v, r)
		if err != nil {
			return nil, err
		}
		if n != v {
			updates[k] = n
			changed[k] = n
		}
	}
	return changed, nil
}

// normalizeConfigCommands 는 설정 파일에 이미 있는 명령 값을 절대 경로로 바꿔 저장한다 (service install).
// 명령 키만 읽고, 다른 값(API 키 등)은 건드리거나 출력하지 않는다.
func normalizeConfigCommands(configPath string, r pathResolver) (map[string]string, error) {
	vals, err := config.Read(configPath)
	if err != nil {
		return nil, err
	}
	updates := map[string]string{}
	for _, k := range commandKeys {
		if v := vals[k]; v != "" {
			updates[k] = v
		}
	}
	changed, err := normalizeCommandUpdates(updates, r)
	if err != nil || len(changed) == 0 {
		return changed, err
	}
	return changed, config.Set(configPath, changed)
}

// pythonSearchDirs 는 서비스가 Python 을 못 찾을 때 뒤져 볼 설치 위치 패턴이다 (Windows).
func pythonSearchDirs() []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	sysDrive := os.Getenv("SystemDrive")
	if sysDrive == "" {
		sysDrive = "C:"
	}
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		pf = sysDrive + `\Program Files`
	}
	return []string{
		filepath.Join(sysDrive+`\`, "Users", "*", "AppData", "Local", "Programs", "Python", "Python3*", "python.exe"), // 내 계정에만 설치
		filepath.Join(pf, "Python3*", "python.exe"),           // 모든 사용자용
		filepath.Join(sysDrive+`\`, "Python3*", "python.exe"), // 예전 기본 위치
	}
}

// findPython 은 패턴에 맞는 python.exe 중 버전이 가장 높은 것을 고른다.
func findPython(patterns []string) string {
	var found []string
	for _, p := range patterns {
		m, _ := filepath.Glob(p)
		found = append(found, m...)
	}
	if len(found) == 0 {
		return ""
	}
	// Python312 > Python39 가 되도록 폴더 이름의 숫자를 비교한다.
	ver := func(p string) int {
		d := strings.ToLower(filepath.Base(filepath.Dir(p)))
		d = strings.TrimPrefix(d, "python")
		n := 0
		for _, c := range d {
			if c < '0' || c > '9' {
				break
			}
			n = n*10 + int(c-'0')
		}
		if n < 100 { // "39" → 309 처럼 3.x 를 세 자리로 맞춘다
			n = (n/10)*100 + n%10
		}
		return n
	}
	sort.SliceStable(found, func(i, j int) bool { return ver(found[i]) > ver(found[j]) })
	return found[0]
}

// fixServiceCommands 는 서비스 시작 때 명령 환경 변수를 점검한다. 프로그램을 못 찾고 Python 이면
// 설치 위치에서 찾아 바꾼다. 로그에 남길 문장들을 돌려준다 (값 전체가 아니라 키와 프로그램 경로만).
func fixServiceCommands(lookPath func(string) (string, error), patterns []string) []string {
	var notes []string
	for _, k := range commandKeys {
		v := os.Getenv(k)
		if v == "" {
			continue
		}
		args, err := autotag.SplitCommand(v)
		if err != nil || len(args) == 0 {
			continue
		}
		if filepath.IsAbs(args[0]) || strings.ContainsAny(args[0], `/\`) {
			continue // 경로로 적은 프로그램은 그대로 (상대 경로는 설정 파일 폴더 기준)
		}
		if _, err := lookPath(args[0]); err == nil && !isPythonLauncher(args[0]) {
			continue
		}
		if !isPythonLauncher(args[0]) {
			notes = append(notes, k+": program "+args[0]+" not found for the service account; use a full path")
			continue
		}
		exe := findPython(patterns)
		if exe == "" {
			if _, err := lookPath(args[0]); err != nil {
				notes = append(notes, k+": python not found for the service account; set a full path to python.exe")
			}
			continue
		}
		args[0] = exe
		os.Setenv(k, joinCommand(args))
		notes = append(notes, k+": using "+filepath.ToSlash(exe))
	}
	return notes
}
