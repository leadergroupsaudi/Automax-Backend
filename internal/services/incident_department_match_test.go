package services

import (
	"testing"

	"github.com/automax/backend/internal/models"
	"github.com/google/uuid"
)

func TestMostSpecificDepartment(t *testing.T) {
	parent := models.Department{ID: uuid.New(), Name: "Ministry", Level: 0}
	parent.Locations = []models.Location{{Name: "Kuwait"}}
	child := models.Department{ID: uuid.New(), Name: "Web portals", Level: 1}
	peer := models.Department{ID: uuid.New(), Name: "Report", Level: 0}

	got := mostSpecificDepartment([]models.Department{parent, peer, child})
	if got == nil || got.ID != child.ID {
		t.Fatalf("the deeper department should be used, got %#v", got)
	}
	if len(got.Locations) != 0 {
		t.Fatalf("expected associations to be left off the incident response")
	}

	later := models.Department{ID: uuid.New(), Name: "Beta", Level: 0, SortOrder: 2}
	earlier := models.Department{ID: uuid.New(), Name: "Alpha", Level: 0, SortOrder: 1}
	got = mostSpecificDepartment([]models.Department{later, earlier})
	if got == nil || got.ID != earlier.ID {
		t.Fatalf("equal depth should use the lower sort order, got %#v", got)
	}

	zeta := models.Department{ID: uuid.New(), Name: "Zeta", Level: 0}
	alpha := models.Department{ID: uuid.New(), Name: "Alpha", Level: 0}
	got = mostSpecificDepartment([]models.Department{zeta, alpha})
	if got == nil || got.ID != alpha.ID {
		t.Fatalf("equal depth and sort should use the name, got %#v", got)
	}
	if mostSpecificDepartment(nil) != nil {
		t.Fatal("no match should stay unassigned")
	}
}

func TestPlaceholderLocation(t *testing.T) {
	if !placeholderLocation("Default") || !placeholderLocation(" default ") {
		t.Fatal("Default is the unset location")
	}
	if placeholderLocation("Jeddah") || placeholderLocation("") {
		t.Fatal("a real location must still be used for the department match")
	}
}

func TestChooseDepartment(t *testing.T) {
	classDept := models.Department{ID: uuid.New(), Name: "From classification", Level: 0}
	classChild := models.Department{ID: uuid.New(), Name: "Classification child", Level: 1}
	locDept := models.Department{ID: uuid.New(), Name: "From location"}
	shared := models.Department{ID: uuid.New(), Name: "Shared", Level: 0}
	sharedChild := models.Department{ID: uuid.New(), Name: "Shared child", Level: 2}

	got := chooseDepartment([]models.Department{shared}, nil, nil)
	if got == nil || got.Name != "Shared" {
		t.Fatalf("one shared match should be used, got %#v", got)
	}
	got = chooseDepartment([]models.Department{shared, sharedChild}, nil, nil)
	if got == nil || got.ID != sharedChild.ID {
		t.Fatalf("several shared matches should use the most specific, got %#v", got)
	}
	got = chooseDepartment(nil, []models.Department{classDept}, nil)
	if got == nil || got.ID != classDept.ID {
		t.Fatalf("classification-only match should be used when the location has no departments, got %#v", got)
	}
	got = chooseDepartment(nil, nil, []models.Department{locDept})
	if got == nil || got.ID != locDept.ID {
		t.Fatalf("location-only match should be used when the classification has no departments, got %#v", got)
	}
	got = chooseDepartment(nil, []models.Department{classDept, classChild}, []models.Department{locDept})
	if got == nil || got.ID != classChild.ID {
		t.Fatalf("disjoint matches should use the most specific classification department, got %#v", got)
	}
	got = chooseDepartment(nil, []models.Department{classDept, classChild}, nil)
	if got == nil || got.ID != classChild.ID {
		t.Fatalf("several classification matches should use the most specific, got %#v", got)
	}
}
