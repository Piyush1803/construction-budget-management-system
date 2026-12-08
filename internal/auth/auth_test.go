package auth

import (
	"strings"
	"testing"
	"time"
)

func TestHashAndCheckPassword(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("unexpected hash format: %s", h)
	}
	if ok, err := CheckPassword("correct horse", h); err != nil || !ok {
		t.Fatalf("right password rejected: ok=%v err=%v", ok, err)
	}
	if ok, _ := CheckPassword("Correct horse", h); ok {
		t.Fatal("wrong password accepted")
	}
	h2, _ := HashPassword("correct horse")
	if h == h2 {
		t.Fatal("two hashes of the same password are identical: salt not random")
	}
}

func TestCheckPasswordRejectsBadHashes(t *testing.T) {
	good, _ := HashPassword("x")
	parts := strings.Split(good, "$")
	bad := []string{
		"",
		"plaintext",
		"$2a$10$abcdefghijklmnopqrstuv", // bcrypt
		strings.Replace(good, "argon2id", "argon2i", 1),
		strings.Replace(good, "v=19", "v=16", 1),
		strings.Replace(good, "m=65536", "m=99999999", 1), // absurd memory: refuse, don't allocate
		strings.Join(append(parts[:4:4], "!!", parts[5]), "$"),
	}
	for _, h := range bad {
		if _, err := CheckPassword("x", h); err == nil {
			t.Errorf("hash %q accepted, want ErrInvalidHash", h)
		}
	}
}

func TestRoleIn(t *testing.T) {
	if !RoleOwner.In(Managers...) || !RolePM.In(Managers...) {
		t.Fatal("owner and pm must be managers")
	}
	if RoleSupervisor.In(Managers...) || RoleViewer.In(Managers...) {
		t.Fatal("supervisor and viewer must not be managers")
	}
	if !RoleAdmin.In() {
		t.Fatal("admin must be allowed everywhere")
	}
}

func TestLoginLimiter(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	l := NewLoginLimiter(3, 15*time.Minute)
	l.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		if l.Blocked("a") {
			t.Fatalf("blocked after %d failures, want 3 allowed", i)
		}
		l.Fail("a")
	}
	if !l.Blocked("a") {
		t.Fatal("not blocked after 3 failures")
	}
	if l.Blocked("b") {
		t.Fatal("other key blocked")
	}

	now = now.Add(16 * time.Minute) // window passed
	if l.Blocked("a") {
		t.Fatal("still blocked after the window")
	}

	l.Fail("a")
	l.Reset("a")
	if l.Blocked("a") || len(l.failures) != 0 {
		t.Fatal("reset did not clear the key")
	}
}
