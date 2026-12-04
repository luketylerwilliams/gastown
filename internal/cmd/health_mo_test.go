package cmd

import (
	"reflect"
	"testing"
)

// hq-w68p1: the legacy hardcoded {hq,gt,mo} probe list is the source of the
// recurring "database not found: mo" ComInitDB storms. Health probes must
// never open a database-scoped connection (handshake USE) against a DB that
// does not exist on the server.

func TestFilteredProductionDBsPrunesMissing(t *testing.T) {
	// port 1 is not a listening Dolt server: discovery fails, legacy list
	// must be returned unchanged (fail-open to legacy behavior).
	got := filteredProductionDBs(1, []string{"hq", "gt", "mo"})
	if !reflect.DeepEqual(got, []string{"hq", "gt", "mo"}) {
		t.Errorf("discovery-failure fallback = %v, want legacy [hq gt mo]", got)
	}
}

func TestFilteredProductionDBsLiveServer(t *testing.T) {
	// Against the live shared server (if present), 'mo' must never be in the
	// probe list while the town DBs that exist are kept. Skips cleanly when
	// no server is listening.
	const livePort = 3307
	existing := existingDatabases(livePort)
	if existing == nil {
		t.Skip("no local Dolt server reachable")
	}
	if existing["mo"] {
		t.Skip("town genuinely provisions a 'mo' database")
	}
	got := filteredProductionDBs(livePort, []string{"hq", "gt", "mo"})
	for _, name := range got {
		if name == "mo" {
			t.Errorf("probe list includes missing database 'mo': %v", got)
		}
		if !existing[name] {
			t.Errorf("probe list includes unprovisioned database %q: %v", name, got)
		}
	}
	if !existing["hq"] {
		return // hq itself missing: zeroed-rows fallback is acceptable
	}
	found := false
	for _, name := range got {
		if name == "hq" {
			found = true
		}
	}
	if !found {
		t.Errorf("probe list dropped existing database 'hq': %v", got)
	}
}

func TestExistingDatabasesBadPort(t *testing.T) {
	if got := existingDatabases(1); got != nil {
		t.Errorf("existingDatabases(dead port) = %v, want nil", got)
	}
}
