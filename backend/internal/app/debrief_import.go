package app

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"dcsmanager/internal/config"
	"dcsmanager/internal/db"
	"dcsmanager/internal/debrief"
	"dcsmanager/internal/model"
)

// importLastDebrief recovers a flight whose debrief was written to Saved Games
// while the manager was not running. The DCS hook normally sends the debrief
// over TCP at mission end; if the manager is restarted afterwards, the transfer
// is lost but debrief.log remains. The import is skipped when the latest stored
// debrief already has the same content.
func importLastDebrief(database db.Store, cfg config.Config) {
	if database == nil || cfg.Mode == "server" || cfg.SavedGames == "" {
		return
	}
	path := filepath.Join(cfg.SavedGames, "Logs", "debrief.log")
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	content, err := os.ReadFile(path)
	if err != nil || len(content) == 0 {
		return
	}
	latest, err := database.Debriefs(1)
	if err != nil {
		log.Printf("debrief: startup import: %v", err)
		return
	}
	if len(latest) > 0 {
		if full, err := database.Debrief(latest[0].ID); err == nil {
			if full.Size == len(content) && full.Raw == string(content) {
				return // already imported (TCP or previous startup)
			}
		}
		if info.ModTime().UnixMilli() <= latest[0].CreatedAt {
			return // the file predates the newest stored debrief
		}
	}

	parsed, err := debrief.Parse(content)
	if err != nil {
		// A partial write will be retried on the next start; never crash startup.
		log.Printf("debrief: startup import parse failed (%d bytes): %v", len(content), err)
		return
	}
	data := parsed.ToModel()

	openID := database.OpenMissionID()
	missionID := openID
	theatre := cfg.Theatre
	if missionID == 0 {
		recent, err := database.Missions(1)
		if err != nil {
			log.Printf("debrief: startup import missions: %v", err)
			return
		}
		if len(recent) > 0 {
			missionID = recent[0].ID
		}
	}
	if missionID != 0 {
		if mission, err := database.MissionByID(missionID); err == nil && mission.Theatre != "" {
			theatre = mission.Theatre
		}
	}
	name := debriefMissionName(data)
	created := false
	if missionID == 0 {
		if name == "" {
			name = "Imported debrief"
		}
		missionID, err = database.EnsureMissionTagged(name, theatre, db.SourceLive)
		if err != nil {
			log.Printf("debrief: startup import mission: %v", err)
			return
		}
		created = true
	}

	saved, err := database.SaveDebrief(model.Debrief{
		MissionID: missionID,
		Mission:   name,
		Theatre:   theatre,
		Raw:       string(content),
		Parsed:    data,
		Size:      len(content),
		CreatedAt: info.ModTime().UnixMilli(),
	})
	if err != nil {
		log.Printf("debrief: startup import save: %v", err)
		return
	}
	// An imported debrief describes a finished flight. Leaving the mission open
	// makes the tracker treat it as the current session and append live samples
	// to an old flight: the replay then mixes two sorties. This also covers the
	// case where the import itself created the mission (openID was zero).
	if created || (openID != 0 && missionID == openID) {
		if err := database.EndOpenMission(""); err != nil {
			log.Printf("debrief: startup import close mission: %v", err)
		}
	}
	log.Printf("debrief: imported %s (#%d, %d events)", path, saved.ID, len(data.Events))
}

func debriefMissionName(data model.DebriefData) string {
	raw := strings.TrimSpace(data.MissionFilePath)
	if raw == "" {
		return ""
	}
	base := filepath.Base(strings.ReplaceAll(raw, "\\", "/"))
	return strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
}
