// Package scheduler provides the scheduler's capacity enforcement.
package scheduler

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// RigHold represents the mayor's per-rig RE-HOLD state.
// The file lives at <townRoot>/.runtime/rig-hold/<rigName>.json and mirrors the
// town-wide deacon/pause.go pattern. A rig in hold state has its scheduler
// dispatch and daemon respawn suppressed; setting a hold is operator/mayor
// authority (not polecat-writable).
type RigHold struct {
	Paused   bool      `json:"paused"`
	Reason   string    `json:"reason,omitempty"`
	PausedAt time.Time `json:"paused_at"`
	PausedBy string    `json:"paused_by,omitempty"`
	RigName  string    `json:"rig_name"`
}

// HoldFile returns the path to the per-rig hold file.
func HoldFile(townRoot, rigName string) string {
	return filepath.Join(townRoot, ".runtime", "rig-hold", rigName+".json")
}

// IsRigHeld returns (true, hold, nil) when the rig is in RE-HOLD state.
// Returns (false, nil, nil) when no hold file exists or the rig is not held.
// Mirrors the "absent means not held" semantics of deacon.IsPaused.
func IsRigHeld(townRoot, rigName string) (bool, *RigHold, error) {
	path := HoldFile(townRoot, rigName)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil, nil
		}
		return false, nil, err
	}
	var hold RigHold
	if err := json.Unmarshal(data, &hold); err != nil {
		return false, nil, err
	}
	if !hold.Paused {
		return false, &hold, nil
	}
	return true, &hold, nil
}

// SetRigHold writes a per-rig hold file with the given reason and actor.
// The rig name is forced to match the file path (prevents mismatch).
func SetRigHold(townRoot, rigName, reason, pausedBy string) error {
	path := HoldFile(townRoot, rigName)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	hold := RigHold{
		Paused:   true,
		Reason:   reason,
		PausedAt: time.Now().UTC(),
		PausedBy: pausedBy,
		RigName:  rigName,
	}
	data, err := json.MarshalIndent(hold, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

// ClearRigHold removes the per-rig hold file (i.e. lift the hold).
func ClearRigHold(townRoot, rigName string) error {
	path := HoldFile(townRoot, rigName)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
