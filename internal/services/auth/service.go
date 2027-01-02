package auth

import (
	"context"
	"encoding/json"
	"net/http"

	"paysplit/internal/integrations/supabase"
)

type Service struct {
	client *supabase.Client
}

func NewService(client *supabase.Client) *Service {
	return &Service{
		client: client,
	}
}

func (s *Service) Register(
	ctx context.Context,
	email, password string,
) (json.RawMessage, error) {

	return s.client.Request(
		ctx,
		http.MethodPost,
		"/signup",
		"",
		map[string]string{
			"email":    email,
			"password": password,
		},
	)
}

func (s *Service) Login(
	ctx context.Context,
	email, password string,
) (json.RawMessage, error) {

	return s.client.Request(
		ctx,
		http.MethodPost,
		"/token?grant_type=password",
		"",
		map[string]string{
			"email":    email,
			"password": password,
		},
	)
}

func (s *Service) RefreshToken(
	ctx context.Context,
	refreshToken string,
) (json.RawMessage, error) {

	return s.client.Request(
		ctx,
		http.MethodPost,
		"/token?grant_type=refresh_token",
		"",
		map[string]string{
			"refresh_token": refreshToken,
		},
	)
}

func (s *Service) GetUser(
	ctx context.Context,
	accessToken string,
) (json.RawMessage, error) {

	return s.client.Request(
		ctx,
		http.MethodGet,
		"/user",
		accessToken,
		nil,
	)
}

func (s *Service) Logout(
	ctx context.Context,
	accessToken string,
) error {

	_, err := s.client.Request(
		ctx,
		http.MethodPost,
		"/logout?scope=local",
		accessToken,
		nil,
	)

	return err
}


// ResendVerification triggers a rate-limited email verification resend via Supabase Auth (FR-01).
func (s *Service) ResendVerification(ctx context.Context, email string) error {
	_, err := s.client.Request(
		ctx,
		http.MethodPost,
		"/resend",
		"",
		map[string]string{
			"type":  "signup",
			"email": email,
		},
	)
	return err
}

// RegisterWithMetadata creates a Supabase Auth user with optional first/last name metadata (FR-01).
func (s *Service) RegisterWithMetadata(
	ctx context.Context,
	email, password, firstName, lastName string,
) (json.RawMessage, error) {
	payload := map[string]any{
		"email":    email,
		"password": password,
	}
	if firstName != "" || lastName != "" {
		payload["data"] = map[string]string{
			"first_name": firstName,
			"last_name":  lastName,
		}
	}
	return s.client.Request(ctx, http.MethodPost, "/signup", "", payload)
}
