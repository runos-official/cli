package jobs

import (
	"fmt"
	"io"
	"net/http"
)

// SignInEndedError is a 401 on a job that this process could read before: the sign-in ran out and
// could not be renewed. The job itself does not depend on it (FCR 1711).
type SignInEndedError struct {
	JobID string
	Cause error
}

func (e *SignInEndedError) Error() string {
	message := fmt.Sprintf("your sign-in is no longer accepted, so the job can no longer be followed. The job goes on without it. "+
		"Run 'runos login', then 'runos jobs show %s' to see how it ended", e.JobID)
	if e.Cause != nil {
		return fmt.Sprintf("%s (%v)", message, e.Cause)
	}
	return message
}

func (e *SignInEndedError) Unwrap() error { return e.Cause }

/*
get reads one job address and returns the status and at most limit bytes of the answer.

A 401 after an accepted read renews the token and tries once more. The renewal waits for the 401
because each renewal of a browser sign-in is a request of its own, and a follow reads every second.
A 401 on the first read goes back to the caller as it is: that credential never worked.
*/
func (s *Service) get(jobID, reqURL string, limit int64) (int, []byte, error) {
	status, body, err := s.getOnce(reqURL, limit)
	if err != nil || status != http.StatusUnauthorized || !s.accepted {
		return status, body, err
	}
	if s.renew == nil {
		return 0, nil, &SignInEndedError{JobID: jobID}
	}
	token, err := s.renew()
	if err != nil {
		return 0, nil, &SignInEndedError{JobID: jobID, Cause: err}
	}
	s.token = token
	status, body, err = s.getOnce(reqURL, limit)
	if err == nil && status == http.StatusUnauthorized {
		return 0, nil, &SignInEndedError{JobID: jobID}
	}
	return status, body, err
}

func (s *Service) getOnce(reqURL string, limit int64) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodGet, reqURL, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return 0, nil, fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode < http.StatusInternalServerError {
		s.accepted = true
	}
	return resp.StatusCode, body, nil
}
