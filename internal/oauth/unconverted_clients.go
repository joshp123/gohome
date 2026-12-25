package oauth

import "context"

// AccessToken and TriggerRefresh serve the clients that do not use HTTPClient yet.
func (m *Manager) AccessToken(context.Context) (string, error) { return m.currentAccessToken() }

func (m *Manager) TriggerRefresh() { m.triggerRefresh() }
