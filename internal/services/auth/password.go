package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
)

func (s *Service) ForgotPassword(
	ctx context.Context,
	email string,
) error {

	_, err := s.client.Request(
		ctx,
		http.MethodPost,
		"/recover",
		"",
		map[string]string{
			"email": email,
		},
	)

	return err
}

func (s *Service) ResetPassword(
	ctx context.Context,
	email, code, password string,
) error {

	result, err := s.client.Request(
		ctx,
		http.MethodPost,
		"/verify",
		"",
		map[string]string{
			"email": email,
			"token": code,
			"type":  "recovery",
		},
	)

	if err != nil {
		return err
	}

	var session struct {
		AccessToken string `json:"access_token"`
	}

	if err := json.Unmarshal(result, &session); err != nil {
		return err
	}

	if session.AccessToken == "" {
		return errors.New("Recovery session unavailable")
	}

	_, err = s.client.Request(
		ctx,
		http.MethodPut,
		"/user",
		session.AccessToken,
		map[string]string{
			"password": password,
		},
	)

	if err != nil {
		return err
	}

	_, err = s.client.Request(
		ctx,
		http.MethodPost,
		"/logout?scope=global",
		session.AccessToken,
		nil,
	)

	if err != nil {
		log.Println("Post-reset session revocation failed")
	}

	return nil
}
