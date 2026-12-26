package store

import (
	"context"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestApplyMCPWriteCreateSilence(t *testing.T) {
	st := New(testdb.New(t))
	ctx := WithWorkspace(WithProject(context.Background(), DefaultProjectID), DefaultWorkspaceID)
	out, err := st.ApplyMCPWrite(ctx, MCPWriteInput{
		Actor: MCPWriteActor{Type: "api_key", ID: "key_sil", UserID: "usr_sil"},
		Tool:  MCPWriteCreateSilence, IdempotencyKey: "sil-1", SilenceName: "Maintenance",
		Matchers: map[string]string{"monitor": "mon_x"}, Text: "operator", DurationMinutes: 30, Confirm: true,
	})
	if err != nil {
		t.Fatalf("apply create_silence: %v", err)
	}
	t.Logf("result: %s", out.Result)
}
