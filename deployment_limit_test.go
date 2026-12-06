package main

import (
	"encoding/json"
	"testing"
)

func TestDeploymentLimit(t *testing.T) {
	var legacy Account
	if err := json.Unmarshal([]byte(`{"Username":"legacy"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	sites := map[string]Document{
		"alpha":   {Slug: "alpha", Live: "r1", Status: "failed"},
		"bravo":   {Slug: "bravo", Status: "queued"},
		"charlie": {Slug: "charlie", Status: "building"},
		"delta":   {Slug: "delta", Previous: "r2", Status: "draft"},
	}
	state := State{
		Accounts: map[string]Account{
			"public@example.com": {Username: "public", PublicRegistration: true},
			"legacy@example.com": legacy,
		},
		Documents: map[string]map[string]Document{"public": sites, "legacy": sites},
	}
	if err := state.checkDeploymentLimit("public", sites["delta"]); err == nil {
		t.Fatal("a fourth deployment was allowed despite three allocated slots")
	}
	if err := state.checkDeploymentLimit("public", sites["alpha"]); err != nil {
		t.Fatalf("an update to an existing live site was denied: %v", err)
	}
	if err := state.checkDeploymentLimit("legacy", sites["delta"]); err != nil {
		t.Fatalf("an existing invited account was limited: %v", err)
	}
	sites["charlie"] = Document{Slug: "charlie", Status: "failed"}
	if err := state.checkDeploymentLimit("public", sites["delta"]); err != nil {
		t.Fatalf("a failed first build should free its slot: %v", err)
	}
}
