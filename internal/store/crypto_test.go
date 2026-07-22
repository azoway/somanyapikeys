package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootstrapKeyEncryption(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "t.db")

	// 1) generate
	b1, err := BootstrapKeyEncryption(dbPath, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !b1.Generated || b1.Secret == "" || !strings.HasPrefix(b1.Secret, "sk-enc-") {
		t.Fatalf("gen: %+v", b1)
	}
	if err := SetKeyEncryptionSecret(b1.Secret); err != nil {
		t.Fatal(err)
	}
	defer SetKeyEncryptionSecret("")
	if !EncryptionEnabled() {
		t.Fatal("expected encryption on")
	}

	// 2) reload from file, no re-gen
	b2, err := BootstrapKeyEncryption(dbPath, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if b2.Generated || b2.Secret != b1.Secret || !b2.FromFile {
		t.Fatalf("reload: %+v", b2)
	}
	fi, err := os.Stat(b1.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("secret file mode %04o", fi.Mode().Perm())
	}

	// 3) env wins
	b3, err := BootstrapKeyEncryption(dbPath, "sk-enc-from-env-override-test-xx", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !b3.FromEnv || b3.Secret != "sk-enc-from-env-override-test-xx" {
		t.Fatalf("env: %+v", b3)
	}
}

func TestSealOpenKey(t *testing.T) {
	if err := SetKeyEncryptionSecret("test-secret-please-change"); err != nil {
		t.Fatal(err)
	}
	defer SetKeyEncryptionSecret("")

	plain := "nvapi-abcdefghijklmnopqrstuvwxyz012345"
	enc, err := SealKey(plain)
	if err != nil {
		t.Fatal(err)
	}
	if enc == plain || !hasEncPrefix(enc) {
		t.Fatalf("expected encrypted prefix, got %q", enc[:min(20, len(enc))])
	}
	got, err := OpenKey(enc)
	if err != nil || got != plain {
		t.Fatalf("open got=%q err=%v", got, err)
	}
	// plaintext passthrough when no prefix
	got, err = OpenKey(plain)
	if err != nil || got != plain {
		t.Fatalf("plain open %q %v", got, err)
	}
}

func hasEncPrefix(s string) bool {
	return len(s) > 7 && s[:7] == "enc:v1:"
}

func TestImportEncryptedKeys(t *testing.T) {
	if err := SetKeyEncryptionSecret("import-secret"); err != nil {
		t.Fatal(err)
	}
	defer SetKeyEncryptionSecret("")

	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	k1 := "nvapi-testkey-aaaaaaaaaaaaaaaaaaaa"
	k2 := "nvapi-testkey-bbbbbbbbbbbbbbbbbbbb"
	res, err := st.ImportKeys(ctx, ImportOpts{Keys: []string{k1, k1, k2}, Priority: 100})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 2 || res.Skipped < 1 {
		t.Fatalf("inserted=%d skipped=%d", res.Inserted, res.Skipped)
	}
	exported, err := st.ExportKeys(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(exported) != 2 {
		t.Fatalf("export len=%d", len(exported))
	}
	for _, e := range exported {
		if hasEncPrefix(e) {
			t.Fatalf("export should be plaintext, got encrypted")
		}
	}
	// pick candidate must decrypt
	cands, err := st.PickCandidates(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 2 {
		t.Fatalf("cands=%d", len(cands))
	}
	for _, c := range cands {
		if hasEncPrefix(c.Key) || len(c.Key) < 10 {
			t.Fatalf("candidate key not decrypted: %q", c.Key)
		}
	}
}

func TestImportModelMapsAndGatewayModels(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	eps, _ := st.ListEndpoints(ctx)
	epID := eps[0].ID

	res, err := st.ImportModelMaps(ctx, []ModelMapImportItem{
		{ClientModel: "gpt-4o", TargetModel: "meta/llama", EndpointID: 0},
		{ClientModel: "gpt-4o", TargetModel: "meta/llama-2", EndpointID: 0}, // update
		{ClientModel: "local", TargetModel: "x", EndpointID: epID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted < 1 || res.Updated < 1 {
		t.Fatalf("import res=%+v", res)
	}
	_ = st.ReplaceDiscoveredModels(ctx, epID, []DiscoveredModel{{ModelID: "meta/llama-3.1-8b-instruct"}})
	models, err := st.ListGatewayModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) < 2 {
		t.Fatalf("gateway models=%d", len(models))
	}
}

func TestMappedModelInRequestLog(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.InsertRequestLog(ctx, RequestLog{
		RequestID:   "rid-map",
		Method:      "POST",
		Path:        "/v1/chat/completions",
		Model:       "gpt-4o",
		MappedModel: "meta/llama",
		StatusCode:  200,
		Success:     true,
	}); err != nil {
		t.Fatal(err)
	}
	items, total, err := st.ListRequestLogs(ctx, LogFilter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || items[0].MappedModel != "meta/llama" {
		t.Fatalf("mapped=%q total=%d", items[0].MappedModel, total)
	}
}

func TestTokenUsageInStats(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.InsertRequestLog(ctx, RequestLog{
		RequestID: "rid-tok-1", Method: "POST", Path: "/v1/chat/completions",
		StatusCode: 200, Success: true,
		PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertRequestLog(ctx, RequestLog{
		RequestID: "rid-tok-2", Method: "POST", Path: "/v1/chat/completions",
		StatusCode: 200, Success: true,
		PromptTokens: 5, CompletionTokens: 7, TotalTokens: 12,
	}); err != nil {
		t.Fatal(err)
	}
	stats, err := st.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.PromptTokens != 15 || stats.CompletionTokens != 27 || stats.TotalTokens != 42 {
		t.Fatalf("tokens prompt=%d completion=%d total=%d", stats.PromptTokens, stats.CompletionTokens, stats.TotalTokens)
	}
	items, _, err := st.ListRequestLogs(ctx, LogFilter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].TotalTokens == 0 && items[1].TotalTokens == 0 {
		t.Fatalf("list should include token fields: %+v", items)
	}
}
