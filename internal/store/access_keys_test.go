package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBootstrapAndAccessKeys(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "t.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	admin, res, err := BootstrapTokens(ctx, st, dbPath, "", "", EncryptionBootstrap{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if admin == "" || !res.GeneratedAdmin || !res.GeneratedAccess || res.AccessKey == "" {
		t.Fatalf("bootstrap res=%+v admin=%q", res, admin)
	}

	// second boot: no re-gen
	admin2, res2, err := BootstrapTokens(ctx, st, dbPath, "", "", EncryptionBootstrap{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if admin2 != admin || res2.GeneratedAdmin || res2.GeneratedAccess {
		t.Fatalf("second boot regen admin=%q res=%+v", admin2, res2)
	}

	ok, err := st.ValidateAccessKey(ctx, res.AccessKey)
	if err != nil || !ok {
		t.Fatalf("validate %v %v", ok, err)
	}
	ok, err = st.ValidateAccessKey(ctx, "sk-gw-wrong")
	if err != nil || ok {
		t.Fatalf("wrong key should fail")
	}

	// create custom
	ak, err := st.CreateAccessKey(ctx, "team-a", "sk-gw-customcustomcustomcustom")
	if err != nil {
		t.Fatal(err)
	}
	if ak.Key == "" {
		t.Fatal("missing full key on create")
	}
	items, total, err := st.ListAccessKeys(ctx, AccessKeyFilter{})
	if err != nil || total < 2 {
		t.Fatalf("list total=%d err=%v", total, err)
	}
	if items[0].Key != "" {
		t.Fatal("list must not return full key")
	}
	_ = st.SetAccessKeyEnabled(ctx, ak.ID, false)
	ok, _ = st.ValidateAccessKey(ctx, ak.Key)
	if ok {
		t.Fatal("disabled key should fail")
	}

	// reveal full secret by id
	got, err := st.GetAccessKey(ctx, ak.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != ak.Key {
		t.Fatalf("reveal key mismatch got=%q want=%q", got.Key, ak.Key)
	}
	hidden, err := st.GetAccessKey(ctx, ak.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if hidden.Key != "" {
		t.Fatal("non-reveal must omit full key")
	}
}

func TestRestrictDataFiles(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "t.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()

	cred := filepath.Join(dir, "credentials.txt")
	if err := os.WriteFile(cred, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(dbPath, 0o644)

	RestrictDataFiles(dbPath)

	for _, p := range []string{dbPath, cred} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if m := fi.Mode().Perm(); m != 0o600 {
			t.Fatalf("%s mode=%04o want 0600", filepath.Base(p), m)
		}
	}
	di, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Open sets dir to 0700
	if m := di.Mode().Perm(); m&0o077 != 0 {
		t.Fatalf("dir should not be group/other accessible, mode=%04o", m)
	}
}
