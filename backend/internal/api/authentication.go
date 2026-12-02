package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/auth"
)

func (a *API) cookieName() string {
	if a.config.Secure {
		return "__Host-containerwatch_session"
	}
	return "containerwatch_session"
}

func (a *API) token(r *http.Request) string {
	cookies := r.CookiesNamed(a.cookieName())
	if len(cookies) != 1 {
		return ""
	}
	return cookies[0].Value
}

func (a *API) setCookie(w http.ResponseWriter, token string, expires time.Time, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: a.cookieName(), Value: token, Path: "/", Expires: expires, MaxAge: maxAge,
		Secure: a.config.Secure, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
}

func (a *API) login(w http.ResponseWriter, r *http.Request) error {
	if !a.limit.allow(r.RemoteAddr, time.Now()) {
		return rateLimited(w)
	}
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		return err
	}
	email, err := auth.NormalizeEmail(input.Email)
	if err != nil || len(input.Password) == 0 || len(input.Password) > auth.MaxPassword {
		return problem(http.StatusBadRequest, "invalid_input", "Provide a valid email and password.")
	}
	if !a.limit.tryPasswordCheck() {
		return rateLimited(w)
	}
	defer a.limit.finishPasswordCheck()
	user, token, expiry, err := a.auth.Login(r.Context(), email, input.Password, a.token(r))
	if errors.Is(err, auth.ErrUnauthenticated) {
		return unauthorized()
	}
	if err != nil {
		return err
	}
	a.setCookie(w, token, expiry, int(a.config.SessionTTL.Seconds()))
	success(w, r, user)
	return nil
}

func rateLimited(w http.ResponseWriter) *apiError {
	w.Header().Set("Retry-After", "60")
	return problem(http.StatusTooManyRequests, "rate_limited", "Too many login requests. Try again later.")
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) error {
	if err := a.auth.Revoke(r.Context(), a.token(r)); err != nil {
		return err
	}
	a.setCookie(w, "", time.Unix(1, 0).UTC(), -1)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *API) me(w http.ResponseWriter, r *http.Request) error {
	user, _ := auth.CurrentUser(r.Context())
	success(w, r, user)
	return nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	return decodeJSONLimit(w, r, target, 8*1024)
}

func decodeJSONLimit(w http.ResponseWriter, r *http.Request, target any, limit int64) error {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return problem(http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json.")
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return jsonError(err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return jsonError(err)
	}
	return nil
}

func jsonError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return problem(http.StatusRequestEntityTooLarge, "body_too_large", "Request body is too large.")
	}
	return problem(http.StatusBadRequest, "invalid_json", "Provide a single valid JSON object with the expected fields.")
}
