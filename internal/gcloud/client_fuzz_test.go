package gcloud

import (
	"strings"
	"testing"
)

func FuzzParseWorkstationName(f *testing.F) {
	f.Add(
		"projects/my-project/locations/us-central1/workstationClusters/my-cluster/workstationConfigs/my-config/workstations/my-ws",
	)
	f.Add("")
	f.Add("not/a/workstation/name")

	f.Fuzz(func(t *testing.T, name string) {
		workstation := ParseWorkstationName(name)

		parts := strings.Split(name, "/")
		if len(parts) != 10 ||
			parts[0] != "projects" ||
			parts[2] != "locations" ||
			parts[4] != "workstationClusters" ||
			parts[6] != "workstationConfigs" ||
			parts[8] != "workstations" ||
			parts[1] == "" || parts[3] == "" || parts[5] == "" || parts[7] == "" || parts[9] == "" {
			return
		}

		roundTrip := strings.Join([]string{
			"projects", workstation.Project,
			"locations", workstation.Region,
			"workstationClusters", workstation.Cluster,
			"workstationConfigs", workstation.Config,
			"workstations", workstation.Name,
		}, "/")
		if roundTrip != name {
			t.Fatalf("ParseWorkstationName() round trip = %q, want %q", roundTrip, name)
		}
	})
}
