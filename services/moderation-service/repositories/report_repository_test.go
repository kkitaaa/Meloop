package repositories

import (
	"errors"
	"strings"
	"testing"
)

func TestSnapshotPreviewUsesFirst140Characters(t *testing.T) {
	text := strings.Repeat("á", 141)
	preview, err := snapshotPreview(`{"text":"`+text+`"}`, 140)
	if err != nil {
		t.Fatal(err)
	}
	if got := []rune(preview); len(got) != 140 {
		t.Fatalf("preview length = %d, want 140", len(got))
	}
	if preview != strings.Repeat("á", 140) {
		t.Fatalf("preview = %q, want first 140 snapshot characters", preview)
	}
}

func TestValidateStatusChangeEnforcesTransitionsAndOwnership(t *testing.T) {
	assigned := "moderator-1"
	owner := "user-1"
	other := "moderator-2"
	tests := []struct {
		name        string
		from        string
		to          string
		actor       string
		assigned    *string
		reportOwner *string
		note        string
		resolution  string
		wantErr     error
	}{
		{name: "take pending report", from: "pendiente", to: "en_revision", actor: "moderator-1"},
		{name: "report already assigned", from: "en_revision", to: "en_revision", actor: "moderator-2", assigned: &assigned, wantErr: ErrAlreadyAssigned},
		{name: "cannot take own content", from: "pendiente", to: "en_revision", actor: owner, reportOwner: &owner, wantErr: ErrConflictOfInterest},
		{name: "release only by assignee", from: "en_revision", to: "pendiente", actor: other, assigned: &assigned, wantErr: ErrNotAssignedModerator},
		{name: "resolve requires note", from: "en_revision", to: "resuelto", actor: assigned, assigned: &assigned, resolution: "descartado", wantErr: ErrResolutionRequired},
		{name: "resolve requires allowed resolution", from: "en_revision", to: "resuelto", actor: assigned, assigned: &assigned, note: "done", resolution: "ignored", wantErr: ErrInvalidResolution},
		{name: "cannot move resolved report", from: "resuelto", to: "pendiente", actor: assigned, assigned: &assigned, wantErr: ErrInvalidTransition},
		{name: "cannot resolve own content", from: "en_revision", to: "resuelto", actor: owner, assigned: &owner, reportOwner: &owner, note: "done", resolution: "descartado", wantErr: ErrConflictOfInterest},
		{name: "assigned moderator resolves", from: "en_revision", to: "resuelto", actor: assigned, assigned: &assigned, note: "acción aplicada", resolution: "accion_aplicada"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateStatusChange(test.from, test.to, test.actor, test.assigned, test.reportOwner, test.note, test.resolution)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("error = %v, want %v", err, test.wantErr)
			}
		})
	}
}

func TestValidStatusTransitionRejectsBackwardAndTerminalMoves(t *testing.T) {
	for _, transition := range [][2]string{
		{"en_revision", "en_revision"},
		{"resuelto", "pendiente"},
		{"resuelto", "escalado"},
		{"escalado", "pendiente"},
		{"pendiente", "resuelto"},
	} {
		if validStatusTransition(transition[0], transition[1]) {
			t.Errorf("transition %q -> %q is unexpectedly allowed", transition[0], transition[1])
		}
	}
}
