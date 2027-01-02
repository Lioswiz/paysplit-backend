package adminauth

import (
	"context"
	"testing"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("StrongPass123")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !VerifyPassword("StrongPass123", hash) {
		t.Fatal("expected valid password to verify")
	}
	if VerifyPassword("WrongPass123", hash) {
		t.Fatal("expected wrong password to fail verification")
	}
}

func TestRejectCustomerJWTPrefix(t *testing.T) {
	svc := NewService(nil)
	if _, err := svc.Authenticate(context.Background(), "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.fake.customer"); err != ErrSessionInvalid {
		t.Fatalf("expected ErrSessionInvalid for customer JWT, got %v", err)
	}
}

func TestHasRoleHierarchy(t *testing.T) {
	if !HasRole("super_admin", "ops_admin") {
		t.Fatal("super_admin should satisfy ops_admin")
	}
	if HasRole("viewer", "ops_admin") {
		t.Fatal("viewer must not satisfy ops_admin")
	}
	if !HasRole("ops_admin", "ops_admin") {
		t.Fatal("ops_admin should satisfy ops_admin")
	}
}
