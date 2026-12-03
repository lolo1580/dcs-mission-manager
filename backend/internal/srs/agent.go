package srs

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dcsmanager/internal/model"
)

// AgentRequest is sent by a Linux backend to the Windows SRS agent.
type AgentRequest struct {
	Text      string   `json:"text"`
	Audio     string   `json:"audio,omitempty"` // base64 audio file
	ImpactLat *float64 `json:"impactLat,omitempty"`
	ImpactLng *float64 `json:"impactLng,omitempty"`
	TargetLat *float64 `json:"targetLat,omitempty"`
	TargetLng *float64 `json:"targetLng,omitempty"`
}

// AgentConfig configures the Windows-side agent.
type AgentConfig struct {
	Listen string
	Token  string
	SRS    Config
	Logger *log.Logger
}

// sendAgent posts one announcement to the Windows agent.
func (a *Announcer) sendAgent(ctx context.Context, ann *Announcement, text, audio string) error {
	if a.cfg.AgentURL == "" {
		return errors.New("SRS agent URL is not configured")
	}
	req := AgentRequest{Text: text}
	if audio != "" {
		raw, err := os.ReadFile(audio)
		if err != nil {
			return err
		}
		req.Audio = base64.StdEncoding.EncodeToString(raw)
	}
	if ann != nil {
		req.ImpactLat = ann.Pass.ImpactLat
		req.ImpactLng = ann.Pass.ImpactLng
		req.TargetLat = ann.Pass.TargetLat
		req.TargetLng = ann.Pass.TargetLng
	}
	body, err := json.Marshal(req)
	if err != nil {
		return err
	}
	url := strings.TrimRight(a.cfg.AgentURL, "/") + "/announce"
	reqCtx, cancel := context.WithTimeout(ctx, a.cfg.Timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if a.cfg.AgentToken != "" {
		httpReq.Header.Set("Authorization", "Bearer "+a.cfg.AgentToken)
	}
	resp, err := (&http.Client{Timeout: a.cfg.Timeout}).Do(httpReq)
	if err != nil {
		return fmt.Errorf("SRS agent %s: %w", url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("SRS agent: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("SRS agent response: %w", err)
	}
	if !out.OK {
		if out.Error == "" {
			out.Error = "announcement rejected"
		}
		return errors.New(out.Error)
	}
	return nil
}

// RunAgent serves /announce and /health until ctx is cancelled. It is meant to
// run on the Windows PC that owns DCS-SR-ExternalAudio.exe.
func RunAgent(ctx context.Context, cfg AgentConfig) error {
	logger := cfg.Logger
	if logger == nil {
		logger = log.Default()
	}
	cfg.SRS = cfg.SRS.withDefaults()
	listen := cfg.Listen
	if listen == "" {
		listen = "127.0.0.1:7782"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","service":"dcsmanager-srs-agent"}`))
	})
	mux.HandleFunc("/announce", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAgentJSON(w, http.StatusMethodNotAllowed, false, "POST required")
			return
		}
		if !agentAuthorized(r, cfg.Token) {
			writeAgentJSON(w, http.StatusUnauthorized, false, "invalid token")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
		var req AgentRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAgentJSON(w, http.StatusBadRequest, false, err.Error())
			return
		}
		text := strings.TrimSpace(req.Text)
		if text == "" && req.Audio == "" {
			writeAgentJSON(w, http.StatusBadRequest, false, "text or audio is required")
			return
		}

		var audioPath string
		if req.Audio != "" {
			raw, err := base64.StdEncoding.DecodeString(req.Audio)
			if err != nil {
				writeAgentJSON(w, http.StatusBadRequest, false, "invalid audio: "+err.Error())
				return
			}
			ext := "." + strings.TrimPrefix(cfg.SRS.TTSFormat, ".")
			audioPath = filepath.Join(os.TempDir(), fmt.Sprintf("dcsmanager-agent-%d%s", time.Now().UnixNano(), ext))
			if err := os.WriteFile(audioPath, raw, 0o600); err != nil {
				writeAgentJSON(w, http.StatusInternalServerError, false, err.Error())
				return
			}
			defer os.Remove(audioPath)
		}

		ann := &Announcement{Pass: model.RangePass{
			ImpactLat: req.ImpactLat,
			ImpactLng: req.ImpactLng,
			TargetLat: req.TargetLat,
			TargetLng: req.TargetLng,
		}}
		runCtx, cancel := context.WithTimeout(r.Context(), cfg.SRS.Timeout)
		defer cancel()
		if err := runCommand(runCtx, cfg.SRS.ExePath, cfg.SRS.commandArgs(ann, text, audioPath)); err != nil {
			logger.Printf("srs-agent: announcement failed: %v", err)
			writeAgentJSON(w, http.StatusBadGateway, false, err.Error())
			return
		}
		writeAgentJSON(w, http.StatusOK, true, "")
	})

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	logger.Printf("srs-agent: listening on %s (exe %q)", ln.Addr(), cfg.SRS.ExePath)
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	err = srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func agentAuthorized(r *http.Request, token string) bool {
	if token == "" {
		return true
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	got := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	return subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}

func writeAgentJSON(w http.ResponseWriter, status int, ok bool, errText string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": ok, "error": errText})
}
