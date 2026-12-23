package httpapi

import (
	"errors"
	"net/http"

	"github.com/Kadrick/home/backend/internal/aidevice"
)

// GPUSetup 은 웹에서 시키는 GPU 용 프로그램 설치다 (cmd/server/gpu_setup.go).
type GPUSetup interface {
	Available() bool
	Status() aidevice.Setup
	Start() error
}

// AIInfo 는 AI 모델 상태 화면에 필요한 것이다.
type AIInfo struct {
	Card         func() *aidevice.Card // nil 이면 GPU 를 찾지 않는다
	TagDevice    string                // 지금 쓰는 AUTOTAG_DEVICE
	CutoutDevice string                // 지금 쓰는 CUTOUT_DEVICE
	Setup        GPUSetup              // nil 이면 웹에서 설치할 수 없다
}

// 모델 상태.
const (
	modelOff     = "off"
	modelIdle    = "idle" // 켜져 있지만 아직 쓰지 않아 어디서 도는지 모른다
	modelLoading = "loading"
	modelReady   = "ready"
	modelError   = "error"
)

type aiModel struct {
	ID    string `json:"id"`    // autotag | autoadjust | cutout
	State string `json:"state"` // off | idle | loading | ready | error
	// Setting 은 장치를 고르는 설정 키다. 비면 고를 수 없는 모델(CPU 전용)이다.
	Setting string            `json:"setting,omitempty"`
	Choice  string            `json:"choice,omitempty"`
	Runtime *aidevice.Runtime `json:"runtime,omitempty"`
	Error   string            `json:"error,omitempty"`
}

type aiStatus struct {
	GPU    *aidevice.Card `json:"gpu"` // 없으면 null
	Models []aiModel      `json:"models"`
	// CanSetupGPU 면 POST /api/ai/gpu 로 태깅 AI 를 GPU 용으로 바꿀 수 있다.
	CanSetupGPU bool           `json:"canSetupGpu"`
	Setup       aidevice.Setup `json:"setup"`
}

// GET /api/ai : 서버가 쓰는 AI 모델과 연산 장치
func (a *serverAPI) aiStatus(w http.ResponseWriter, r *http.Request) {
	ai := a.info.AI
	st := aiStatus{}
	if ai.Card != nil {
		st.GPU = ai.Card()
	}
	if ai.Setup != nil {
		st.CanSetupGPU, st.Setup = ai.Setup.Available(), ai.Setup.Status()
	}

	tag := aiModel{ID: "autotag", State: modelOff, Setting: "AUTOTAG_DEVICE", Choice: ai.TagDevice}
	if m := a.autotag.Model(); m.On {
		tag.Runtime, tag.Error = m.Runtime, m.Error
		switch {
		case m.Runtime != nil:
			tag.State = modelReady
		case m.Error != "":
			tag.State = modelError
		default:
			tag.State = modelLoading
		}
	}

	adjust := aiModel{ID: "autoadjust", State: modelOff}
	if s := a.autoadj.Status(r.Context()); s.Mode == "command" {
		// NumPy 로만 계산하므로 언제나 CPU 다. 편집 300장을 배우는 계산이 0.1초도 안 걸린다.
		adjust.State, adjust.Error = modelReady, s.Error
		adjust.Runtime = &aidevice.Runtime{Device: aidevice.CPU, Library: "NumPy"}
		if s.Error != "" {
			adjust.State, adjust.Runtime = modelError, nil
		}
	}

	// 인물 찾기는 쓸 때만 띄우고 쉬면 끝낸다. 상태를 보려고 새로 띄우지 않고 마지막에 쓴 결과를 보여준다.
	cut := aiModel{ID: "cutout", State: modelOff, Setting: "CUTOUT_DEVICE", Choice: ai.CutoutDevice}
	if a.cutout != nil {
		cut.State = modelIdle
		if s := a.cutout.Status(); s.Runtime.Device != "" {
			cut.State = modelReady
			cut.Runtime = &aidevice.Runtime{
				Device: s.Runtime.Device, DeviceName: s.Runtime.DeviceName, Reason: s.Runtime.Reason,
				Library: s.Runtime.Library, Model: s.Model,
			}
		}
	}
	st.Models = []aiModel{tag, adjust, cut}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, st)
}

// POST /api/ai/gpu : 태깅 AI 를 GPU 용으로 설치 → 202. 진행은 GET /api/ai 의 setup, 끝나면 서버가 다시 시작된다
func (a *serverAPI) setupGPU(w http.ResponseWriter, r *http.Request) {
	err := aidevice.ErrNotInstalled
	if a.info.AI.Setup != nil {
		err = a.info.AI.Setup.Start()
	}
	switch {
	case err == nil:
		a.log.Info("gpu setup requested from web")
		w.WriteHeader(http.StatusAccepted)
	case errors.Is(err, aidevice.ErrRunning):
		writeError(w, http.StatusConflict, "gpu_setup_running", "이미 설치하는 중입니다")
	case errors.Is(err, aidevice.ErrNoCard):
		writeError(w, http.StatusConflict, "no_gpu", "이 PC 에서 NVIDIA 그래픽카드를 찾지 못했습니다")
	case errors.Is(err, aidevice.ErrNotInstalled):
		writeError(w, http.StatusConflict, "autotag_not_installed", "먼저 서버 PC 에서 home autotag install 로 태깅 AI 를 설치하세요")
	case errors.Is(err, aidevice.ErrDiskSpace):
		writeError(w, http.StatusConflict, "disk_space", "서버 프로그램이 있는 디스크에 10GB 이상 비어 있어야 합니다")
	default:
		a.internalError(w, r, err)
	}
}
