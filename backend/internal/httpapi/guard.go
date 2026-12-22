package httpapi

import (
	"net"
	"net/http"
	"strings"
)

// adminGuard 는 서버 자체를 바꾸는 요청(설정 저장, 다시 시작)을 이 서버의 웹 화면에서 온 것만 받는다.
//
// 관리용 서버에는 로그인이 없다. 집 내부망에만 열어도, 집 안의 브라우저가 악성 웹 사이트를 열면
// 그 사이트가 브라우저를 시켜 이 서버로 요청을 보낼 수 있다. 두 가지를 막는다.
//   - 다른 사이트에서 온 요청(CSRF): Sec-Fetch-Site 와 Origin 을 확인한다.
//   - DNS 리바인딩: 공격자 도메인이 이 서버 IP 를 가리키게 하면 위 확인을 통과하므로,
//     Host 가 IP·집 안에서 쓰는 이름·Tailscale 이름·extraHosts(PUBLIC_URL)일 때만 받는다.
func adminGuard(extraHosts ...string) func(http.Handler) http.Handler {
	cross := http.NewCrossOriginProtection()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := cross.Check(r); err != nil {
				writeError(w, http.StatusForbidden, "cross_origin", "다른 사이트에서 온 요청은 받지 않습니다")
				return
			}
			if !trustedHost(r.Host, extraHosts) {
				writeError(w, http.StatusForbidden, "untrusted_host",
					"이 주소로는 서버 설정을 바꿀 수 없습니다. IP 나 Tailscale 주소로 접속하거나, 서버 PC 에서 PUBLIC_URL 에 이 주소를 설정하세요")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// localSuffixes 는 공개 DNS 에서 남이 가질 수 없는 이름이다 (.ts.net 은 Tailscale 이 관리한다).
var localSuffixes = []string{".local", ".lan", ".home.arpa", ".internal", ".localhost", ".ts.net"}

func trustedHost(hostport string, extra []string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if host == "" {
		return false
	}
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") { // IP, localhost, 컴퓨터 이름
		return true
	}
	for _, s := range localSuffixes {
		if strings.HasSuffix(host, s) {
			return true
		}
	}
	for _, e := range extra {
		if e != "" && strings.EqualFold(host, e) {
			return true
		}
	}
	return false
}
