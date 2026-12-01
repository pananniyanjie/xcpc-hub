package cds

import (
	"net/http/httptest"
	"testing"
)

func TestCLICSQueryFilterAndOutputProjection(t *testing.T) {
	items := []map[string]interface{}{
		{"id": "t1", "name": "Alpha", "organization_id": "org1", "hidden": false},
		{"id": "t2", "name": "Beta", "organization_id": "org2", "hidden": false},
		{"id": "t3", "name": "Gamma", "organization_id": "org1", "hidden": true},
	}

	// 1. Multi-value ids + output field projection
	req := httptest.NewRequest("GET", "/api/contests/c1/teams?ids=t1,t3&output=id,name", nil)
	filtered := applyCLICSListQuery(req, items)
	if len(filtered) != 2 {
		t.Fatalf("expected 2 items for ids=t1,t3, got %d", len(filtered))
	}
	if _, hasOrg := filtered[0]["organization_id"]; hasOrg {
		t.Fatalf("expected organization_id to be omitted by output=id,name projection")
	}
	if filtered[0]["id"] != "t1" || filtered[1]["name"] != "Gamma" {
		t.Fatalf("unexpected projected items: %+v", filtered)
	}

	// 2. Attribute filter (organization_id=org1)
	reqAttr := httptest.NewRequest("GET", "/api/contests/c1/teams?organization_id=org1", nil)
	byOrg := applyCLICSListQuery(reqAttr, items)
	if len(byOrg) != 2 || byOrg[0]["id"] != "t1" || byOrg[1]["id"] != "t3" {
		t.Fatalf("unexpected organization_id filter result: %+v", byOrg)
	}

	// 3. Single-item output projection
	reqItem := httptest.NewRequest("GET", "/api/contests/c1/teams/t2?output=id,organization_id", nil)
	proj := applyCLICSItemOutput(reqItem, items[1])
	if len(proj) != 2 || proj["id"] != "t2" || proj["organization_id"] != "org2" {
		t.Fatalf("unexpected single-item projection: %+v", proj)
	}
}
