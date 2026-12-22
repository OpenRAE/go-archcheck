package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/model"
)

func populatedReportModel() *model.Model {
	return &model.Model{Version: 1, Module: "example.com/m", System: model.Element{ID: "m", Name: `M <img src="https://invalid.example/label" onerror="alert(1)">`, Description: "<script>alert(1)</script> \u65e5\u672c\u8a9e"},
		People: []model.Element{{ID: "user", Name: "User", Description: "A user."}}, ExternalSystems: []model.Element{{ID: "ext", Name: "External", Description: "Outside."}},
		Containers:    []model.Container{{ID: "app", Name: "App", Description: "Application", Technology: "Go"}, {ID: "other", Name: "Other"}, {ID: "alone", Name: "Alone"}},
		Relationships: []model.Relationship{{From: "user", To: "app", Description: "first"}, {From: "app", To: "ext", Description: "second", Technology: "HTTP"}, {From: "user", To: "app", Description: "parallel"}, {From: "app", To: "app", Description: "self"}},
		Layers:        []model.Layer{{ID: "core", Directory: "internal/core", Description: "Core", Isolated: true, Uses: []string{"api"}, External: []model.External{{Path: "example.org/lib/...", Reason: "Parse"}}}, {ID: "api", Directory: "api"}},
		Components:    []model.Component{{ID: "core", Description: "Worker", Packages: []string{"example.com/m/internal/core/..."}, Containers: []string{"app", "other"}, DependsOn: []string{"api"}, Modules: []string{"example.org/lib"}}, {ID: "api", Packages: []string{"example.com/m/api"}, Containers: []string{"app"}}}}
}

func TestBuildReport(t *testing.T) {
	m := populatedReportModel()
	r, err := buildReport(m)
	if err != nil {
		t.Fatal(err)
	}
	if r.ReportVersion != 1 || r.ModelVersion != 1 || r.Scope != "declared" || r.Module != m.Module {
		t.Fatalf("root: %+v", r)
	}
	if diff := cmp.Diff([]string{"core", "api"}, r.Containers[0].Components); diff != "" {
		t.Fatal(diff)
	}
	if diff := cmp.Diff([]string{"core"}, r.Containers[1].Components); diff != "" {
		t.Fatal(diff)
	}
	if r.Components[0].Layer != "core" || r.Layers[0].Components[0] != "core" {
		t.Fatal("ownership")
	}
	if len(r.Relationships) != 4 || r.Relationships[2].Description != "parallel" {
		t.Fatal("relationships lost")
	}
	checkReportJSON(t, r, m)
	checkReportRelationships(t, r, m)
}

func checkReportJSON(t *testing.T, r *architectureReport, m *model.Model) {
	t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	system, ok := root["system"].(map[string]any)
	if len(root) != 11 || !ok || system["description"] != m.System.Description {
		t.Fatalf("contract: %s", data)
	}
	if strings.Contains(string(data), ":null") {
		t.Fatalf("nil collection: %s", data)
	}
}

func checkReportRelationships(t *testing.T, r *architectureReport, m *model.Model) {
	t.Helper()
	if diff := cmp.Diff([]model.Relationship{m.Relationships[0], m.Relationships[2], m.Relationships[1], m.Relationships[3]}, groupedRelationships(r.Relationships)); diff != "" {
		t.Fatal(diff)
	}
	index := indexContainerRelationships(r.Relationships, r.Containers)
	if len(index["app"]) != 4 || len(index["alone"]) != 0 {
		t.Fatal("container relationships")
	}
}

func TestBuildReportEmptyAndInvalid(t *testing.T) {
	m, _, err := model.Parse([]byte(fixtureModel), "model.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r, err := buildReport(m)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), ":null") {
		t.Fatalf("empty collections: %s", data)
	}
	m.Components = []model.Component{{ID: "missing", Packages: []string{"example.com/m/outside"}}}
	if _, err := buildReport(m); err == nil {
		t.Fatal("missing owner accepted")
	}
}

func TestReportRepeatedRelationships(t *testing.T) {
	m := populatedReportModel()
	original := m.Relationships
	for range 1000 {
		m.Relationships = append(m.Relationships, original...)
	}
	r, err := buildReport(m)
	if err != nil {
		t.Fatal(err)
	}
	grouped := groupedRelationships(r.Relationships)
	if len(grouped) != len(m.Relationships) {
		t.Fatal("relationships lost")
	}
	for i := range 1001 {
		if grouped[2*i].Description != "first" || grouped[2*i+1].Description != "parallel" {
			t.Fatal("source order changed")
		}
	}
	index := indexContainerRelationships(r.Relationships, r.Containers)
	if len(index["app"]) != 4004 || len(index["other"]) != 0 {
		t.Fatal("relationship count changed")
	}
}
