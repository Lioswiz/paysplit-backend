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
