// Package config loads backend configuration from DCSMANAGER_* environment
// variables. The manager is local-only: it runs on the same Windows machine as
// DCS.
//
// The manager is local-only: it runs on the same Windows machine as DCS. That is
// a deliberate constraint, not a limitation to work around — it is what lets the
// backend read DCS's own terrain files (airfields, beacons) directly, and it
// removes every networking pitfall (LAN address, firewall, container ports).
package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config holds the runtime configuration of the backend.
type Config struct {
	// Mode is "desktop" (the default) or "server". The desktop mode reads DCS
	// and listens for its telemetry; the server mode only serves the data the
	// desktop uploads and never touches a DCS installation.
	Mode string
	// HTTPAddr is the listen address of the web UI (HTTP + SSE). It defaults to
	// the loopback interface: the manager is local, and the API includes a
	// destructive purge endpoint with no authentication. Set
	// DCSMANAGER_HTTP_ADDR=0.0.0.0:8080 deliberately to reach the UI from another
	// device (a tablet in the cockpit, for instance).
	HTTPAddr string
	// UDPAddr is the listen address for telemetry coming from DCS.
	//
	// 7776, not 7778: DCS-BIOS — which many cockpits run alongside this manager —
	// owns 7778 for its command channel. Binding it too would make one of the two
	// fail to start, and DCS-BIOS' port is the established one.
	UDPAddr string
	// TCPAddr is the listen address for events and downstream commands (Phase 2+).
	TCPAddr string
	// DBPath is the path of the SQLite database.
	DBPath string
	// DBEnabled toggles persistence (SQLite). Disabled keeps everything in memory.
	DBEnabled bool
	// APIToken, when set, is required from non-loopback callers to reach the
	// API (Authorization: Bearer, or ?token= which sets a cookie). It exists for
	// the documented opt-in where the UI is exposed beyond the local machine (a
	// plugin on another host, a tablet). Empty leaves the API open, which is
	// safe only because it then listens on loopback.
	APIToken string
	// Theatre is the default DCS theatre.
	Theatre string
	// LogLevel is one of debug, info, warn, error.
	LogLevel string
	// Debug enables verbose, per-action logging from the API and, once running,
	// from the UI. It is off by default; DCSMANAGER_DEBUG turns it on at startup.
	Debug bool
	// UnitTTL is how long a unit is kept after its last update.
	UnitTTL time.Duration
	// CategoriesFile is an optional JSON file overriding unit type categories.
	CategoriesFile string
	// MaxUnits caps how many units are kept in the store.
	MaxUnits int
	// TrackInterval is how often unit positions are sampled for history.
	TrackInterval time.Duration
	// TrackGrace is how long a unit must be missing before being counted as lost.
	TrackGrace time.Duration
	// TrackRetention is how long tracking history is kept.
	TrackRetention time.Duration
	// SavedGames is the DCS Saved Games folder, when it could be located. It is
	// used to find the installation (through Logs\dcs.log) and to read mission
	// and debrief data. Empty means "not found".
	SavedGames string
	DCSInstall string
	// ChartsDir is the folder holding aeronautical chart scans (approach plates,
	// ground plans). They are documents, never shipped: only indexed and
	// displayed. Empty disables the feature.
	ChartsDir string
	// AdminUser and AdminPassword seed the first server administrator when the
	// users table is empty. They are read only at startup and never stored.
	AdminUser     string
	AdminPassword string
	// SecureCookies marks the session cookie Secure. Set it when the server is
	// reached through HTTPS (the documented reverse-proxy setup).
	SecureCookies bool
	// TLSCert and TLSKey enable native HTTPS when both are set. They are an
	// alternative to terminating TLS in a reverse proxy.
	TLSCert string
	TLSKey  string
	// SMTP configures password-recovery email. Empty host disables the feature.
	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	SMTPFrom     string
	// PublicURL is the address used in reset links.
	PublicURL string
	// PasswordResetTTL is how long a reset link remains valid.
	PasswordResetTTL time.Duration

	// RangeUDPAddr is the UDP address that receives MOOSE RANGE passes from the
	// DCS hook. It is desktop-only: the server profile never ingests telemetry.
	RangeUDPAddr string
	// RangeUDPEnabled toggles the training-range listener.
	RangeUDPEnabled bool
	// RangeAIComment enables one persisted LLM sentence per pass.
	RangeAIComment bool
	// LandingUDPAddr receives S_EVENT_LAND touchdown scores.
	LandingUDPAddr string
	// LandingUDPEnabled toggles the landing listener.
	LandingUDPEnabled bool
	// MooseLua is the optional MOOSE.lua path embedded into generated training
	// missions. Empty means range scoring is inactive in generated missions.
	MooseLua string
	// MCPEnabled toggles the desktop MCP endpoint. The Docker server profile
	// keeps its own scoped MCP endpoint.
	MCPEnabled bool
	// MCPTemplate is the client configuration template shown in Settings.
	MCPTemplate string

	// SRS radio announcements. The executable is the DCS-SR-ExternalAudio.exe
	// shipped with DCS-SimpleRadio-Standalone; announcements are desktop-only.
	SRSEnabled          bool
	SRSExe              string
	SRSFreq             string
	SRSModulation       string
	SRSCoalition        int
	SRSPort             int
	SRSName             string
	SRSVolume           float64
	SRSSpeed            float64
	SRSLang             string
	SRSGender           string
	SRSVoice            string
	SRSTTS              string
	SRSTTSCommand       string
	SRSLLMURL           string
	SRSLLMToken         string
	SRSLLMModel         string
	SRSLLMTimeout       time.Duration
	SRSLLMMaxTokens     int
	SRSTTSURL           string
	SRSTTSToken         string
	SRSTTSModel         string
	SRSTTSVoice         string
	SRSTTSFormat        string
	SRSTTSTimeout       time.Duration
	SRSAgentURL         string
	SRSAgentToken       string
	SRSAgentListen      string
	SRSCoalesce         string
	SRSMinGap           time.Duration
	SRSAggregateWindow  time.Duration
	SRSTimeout          time.Duration
	SRSTransmitAtTarget bool
	SRSAnnounce         string
	// SRSTrainingOnly mutes range and landing calls outside a mission flagged
	// as training.
	SRSTrainingOnly bool
}

// EmailRecovery reports whether password-reset emails can be sent.
func (c Config) EmailRecovery() bool { return c.SMTPHost != "" }

// IsServer reports whether this process runs the multi-user web application.
func (c Config) IsServer() bool { return c.Mode == "server" }

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// savedGamesDir locates the DCS Saved Games folder, honouring an explicit
// DCSMANAGER_SAVED_GAMES override. It is best-effort: an empty result is normal when
// DCS is not installed, and callers must cope with it rather than fail.
func savedGamesDir() string {
	if v := os.Getenv("DCSMANAGER_SAVED_GAMES"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	base := filepath.Join(home, "Saved Games")
	// OpenBeta first: a machine usually has only one, and the beta is the one
	// that is actively used.
	for _, name := range []string{"DCS.openbeta", "DCS"} {
		candidate := filepath.Join(base, name)
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return ""
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// envDuration reads a duration expressed in seconds (integer or decimal).
func envDuration(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return time.Duration(f * float64(time.Second))
		}
	}
	return def
}

// envFloat reads a decimal setting, falling back to def when it is absent or
// malformed (a typo must not make the process fail to start).
func envFloat(key string, def float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}

// coalitionValue maps the friendly coalition names to SRS's 0/1/2 encoding.
func coalitionValue(v string) int {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "0", "spectator", "spectators":
		return 0
	case "1", "red":
		return 1
	case "2", "blue":
		return 2
	default:
		return 2
	}
}

func envBool(key string, def bool) bool {
	if v := os.Getenv(key); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	return def
}

// Load reads the configuration from the environment, applying defaults.
func Load() Config {
	cfg := Config{
		Mode:             strings.ToLower(env("DCSMANAGER_MODE", "desktop")),
		HTTPAddr:         env("DCSMANAGER_HTTP_ADDR", "127.0.0.1:8080"),
		UDPAddr:          env("DCSMANAGER_UDP_ADDR", "127.0.0.1:7776"),
		TCPAddr:          env("DCSMANAGER_TCP_ADDR", "127.0.0.1:7779"),
		DBPath:           env("DCSMANAGER_DB_PATH", "./data/dcsmanager.db"),
		DBEnabled:        envBool("DCSMANAGER_DB_ENABLED", true),
		APIToken:         env("DCSMANAGER_API_TOKEN", ""),
		Theatre:          env("DCSMANAGER_THEATRE", "Caucasus"),
		LogLevel:         strings.ToLower(env("DCSMANAGER_LOG_LEVEL", "info")),
		Debug:            envBool("DCSMANAGER_DEBUG", false),
		UnitTTL:          envDuration("DCSMANAGER_UNIT_TTL", 5*time.Second),
		CategoriesFile:   env("DCSMANAGER_CATEGORIES", "./categories.json"),
		MaxUnits:         envInt("DCSMANAGER_MAX_UNITS", 5000),
		TrackInterval:    envDuration("DCSMANAGER_TRACK_INTERVAL", 3*time.Second),
		TrackGrace:       envDuration("DCSMANAGER_TRACK_GRACE", 15*time.Second),
		TrackRetention:   envDuration("DCSMANAGER_TRACK_RETENTION", 24*time.Hour),
		SavedGames:       savedGamesDir(),
		DCSInstall:       env("DCSMANAGER_DCS_INSTALL", ""),
		ChartsDir:        env("DCSMANAGER_CHARTS_DIR", "./maps_dcs"),
		AdminUser:        env("DCSMANAGER_ADMIN_USER", ""),
		AdminPassword:    env("DCSMANAGER_ADMIN_PASSWORD", ""),
		SecureCookies:    envBool("DCSMANAGER_SECURE_COOKIES", false) || (env("DCSMANAGER_TLS_CERT", "") != "" && env("DCSMANAGER_TLS_KEY", "") != ""),
		TLSCert:          env("DCSMANAGER_TLS_CERT", ""),
		TLSKey:           env("DCSMANAGER_TLS_KEY", ""),
		SMTPHost:         env("DCSMANAGER_SMTP_HOST", ""),
		SMTPPort:         envInt("DCSMANAGER_SMTP_PORT", 587),
		SMTPUser:         env("DCSMANAGER_SMTP_USER", ""),
		SMTPPassword:     env("DCSMANAGER_SMTP_PASSWORD", ""),
		SMTPFrom:         env("DCSMANAGER_SMTP_FROM", "no-reply@localhost"),
		PublicURL:        env("DCSMANAGER_PUBLIC_URL", "http://localhost:8080"),
		PasswordResetTTL: envDuration("DCSMANAGER_PASSWORD_RESET_TTL", 30*time.Minute),

		RangeUDPAddr:      env("DCSMANAGER_RANGE_UDP_ADDR", "127.0.0.1:5005"),
		RangeUDPEnabled:   envBool("DCSMANAGER_RANGE_UDP_ENABLED", true),
		RangeAIComment:    envBool("DCSMANAGER_RANGE_AI_COMMENT", true),
		LandingUDPAddr:    env("DCSMANAGER_LANDING_UDP_ADDR", "127.0.0.1:5006"),
		LandingUDPEnabled: envBool("DCSMANAGER_LANDING_UDP_ENABLED", true),
		MooseLua:          env("DCSMANAGER_MOOSE_LUA", ""),
		MCPEnabled:        envBool("DCSMANAGER_MCP_ENABLED", true),
		MCPTemplate:       env("DCSMANAGER_MCP_TEMPLATE", DefaultMCPTemplate),

		SRSEnabled:          envBool("DCSMANAGER_SRS_ENABLED", false),
		SRSExe:              env("DCSMANAGER_SRS_EXE", ""),
		SRSFreq:             env("DCSMANAGER_SRS_FREQ", "251.0"),
		SRSModulation:       strings.ToUpper(env("DCSMANAGER_SRS_MODULATION", "AM")),
		SRSCoalition:        coalitionValue(env("DCSMANAGER_SRS_COALITION", "red")),
		SRSPort:             envInt("DCSMANAGER_SRS_PORT", 5002),
		SRSName:             env("DCSMANAGER_SRS_NAME", "DCS Manager Range"),
		SRSVolume:           envFloat("DCSMANAGER_SRS_VOLUME", 1.0),
		SRSSpeed:            envFloat("DCSMANAGER_SRS_SPEED", 1.0),
		SRSLang:             env("DCSMANAGER_SRS_LANG", "en-US"),
		SRSGender:           env("DCSMANAGER_SRS_GENDER", ""),
		SRSVoice:            env("DCSMANAGER_SRS_VOICE", ""),
		SRSTTS:              strings.ToLower(env("DCSMANAGER_SRS_TTS", "native")),
		SRSTTSCommand:       env("DCSMANAGER_SRS_TTS_CMD", ""),
		SRSLLMURL:           env("DCSMANAGER_SRS_LLM_URL", ""),
		SRSLLMToken:         env("DCSMANAGER_SRS_LLM_TOKEN", ""),
		SRSLLMModel:         env("DCSMANAGER_SRS_LLM_MODEL", "nemotron-mini:4b"),
		SRSLLMTimeout:       envDuration("DCSMANAGER_SRS_LLM_TIMEOUT", 25*time.Second),
		SRSLLMMaxTokens:     envInt("DCSMANAGER_SRS_LLM_MAX_TOKENS", 60),
		SRSTTSURL:           env("DCSMANAGER_SRS_TTS_URL", ""),
		SRSTTSToken:         env("DCSMANAGER_SRS_TTS_TOKEN", ""),
		SRSTTSModel:         env("DCSMANAGER_SRS_TTS_MODEL", "kokoro"),
		SRSTTSVoice:         env("DCSMANAGER_SRS_TTS_VOICE", ""),
		SRSTTSFormat:        env("DCSMANAGER_SRS_TTS_FORMAT", "wav"),
		SRSTTSTimeout:       envDuration("DCSMANAGER_SRS_TTS_TIMEOUT", 10*time.Second),
		SRSAgentURL:         env("DCSMANAGER_SRS_AGENT_URL", ""),
		SRSAgentToken:       env("DCSMANAGER_SRS_AGENT_TOKEN", ""),
		SRSAgentListen:      env("DCSMANAGER_SRS_AGENT_LISTEN", "127.0.0.1:7782"),
		SRSCoalesce:         strings.ToLower(env("DCSMANAGER_SRS_COALESCE", "aggregate")),
		SRSMinGap:           envDuration("DCSMANAGER_SRS_MIN_GAP", 4*time.Second),
		SRSAggregateWindow:  envDuration("DCSMANAGER_SRS_AGGREGATE_WINDOW", 2*time.Second),
		SRSTimeout:          envDuration("DCSMANAGER_SRS_TIMEOUT", 30*time.Second),
		SRSTransmitAtTarget: envBool("DCSMANAGER_SRS_TRANSMIT_AT_TARGET", true),
		SRSAnnounce:         strings.ToLower(env("DCSMANAGER_SRS_ANNOUNCE", "all")),
		SRSTrainingOnly:     envBool("DCSMANAGER_SRS_TRAINING_ONLY", true),
	}
	if cfg.Mode == "server" {
		// The server container never receives DCS telemetry and has no sound
		// card: range ingestion and radio announcements are desktop-only.
		cfg.RangeUDPEnabled = false
		cfg.LandingUDPEnabled = false
		cfg.SRSEnabled = false
	}
	if executable, err := os.Executable(); err == nil {
		if root, err := UserDataRoot(); err == nil {
			applyInstalledDefaults(&cfg, executable, root)
		}
	}
	// The Settings tab stores radio configuration in settings.json. Apply it
	// for portable builds too; explicit DCSMANAGER_* variables still win.
	if root, err := UserDataRoot(); err == nil {
		if settings, err := ReadUserSettings(root); err == nil {
			ApplyRadioSettings(&cfg, settings)
			ApplyMCPSettings(&cfg, settings)
		}
	}
	return cfg
}
