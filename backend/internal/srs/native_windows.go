//go:build windows

package srs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// synthesizeNative asks Windows SAPI to write the sentence to a temporary WAV.
// It is used by the Auto-test local player when the voice engine is "native".
func (a *Announcer) synthesizeNative(ctx context.Context, text string) (string, error) {
	path := filepath.Join(os.TempDir(), fmt.Sprintf("dcsmanager-native-%d.wav", time.Now().UnixNano()))
	script := filepath.Join(os.TempDir(), fmt.Sprintf("dcsmanager-native-%d.ps1", time.Now().UnixNano()))
	lines := []string{
		"Add-Type -AssemblyName System.Speech",
		"$s = New-Object System.Speech.Synthesis.SpeechSynthesizer",
	}
	if a.cfg.Voice != "" {
		lines = append(lines, "$s.SelectVoice("+psQuote(a.cfg.Voice)+")")
	}
	lines = append(lines,
		"$s.SetOutputToWaveFile("+psQuote(path)+")",
		"$s.Speak("+psQuote(text)+")",
		"$s.Dispose()",
	)
	if err := os.WriteFile(script, []byte(strings.Join(lines, "\r\n")), 0o600); err != nil {
		return "", err
	}
	defer os.Remove(script)
	runCtx, cancel := context.WithTimeout(ctx, a.cfg.Timeout)
	defer cancel()
	if err := runCommand(runCtx, "powershell.exe", []string{
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script,
	}); err != nil {
		return "", err
	}
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		if err == nil {
			err = fmt.Errorf("SAPI produced an empty wav")
		}
		return "", err
	}
	return path, nil
}

func psQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}
