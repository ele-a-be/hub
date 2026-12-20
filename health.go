package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"
)

// HealthMonitor periodically probes every running production deployment's
// /healthz endpoint through the local container port. Transitions to unhealthy
// and back to healthy are persisted on the deployment record and trigger Web
// Push + email notifications. It never probes preview deployments.
type HealthMonitor struct {
	store  *Store
	pushes *pushService
	cfg    config

	check func(ctx context.Context, port int) error
	alert func(ctx context.Context, title, body, tag string)

	failures map[string]int
}

func newHealthMonitor(store *Store, pushes *pushService, cfg config) *HealthMonitor {
	monitor := &HealthMonitor{
		store:    store,
		pushes:   pushes,
		cfg:      cfg,
		check:    probeHealth,
		failures: map[string]int{},
	}
	monitor.alert = monitor.sendAlert
	return monitor
}

func probeHealth(ctx context.Context, port int) error {
	client := &http.Client{Timeout: 4 * time.Second}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/healthz", port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("health endpoint returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func (m *HealthMonitor) Run(ctx context.Context) {
	interval := time.Duration(m.cfg.healthIntervalSeconds) * time.Second
	if interval <= 0 {
		interval = 60 * time.Second
	}
	m.checkOnce(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.checkOnce(ctx)
		}
	}
}

func (m *HealthMonitor) checkOnce(parent context.Context) {
	threshold := m.cfg.healthFailureThreshold
	if threshold < 1 {
		threshold = 1
	}
	deployments := m.store.ListDeployments()
	active := make(map[string]bool, len(deployments))
	for _, deployment := range deployments {
		if deployment.Kind != "production" || deployment.Status != "running" {
			continue
		}
		active[deployment.ID] = true
		checkCtx, cancel := context.WithTimeout(parent, 5*time.Second)
		err := m.check(checkCtx, deployment.Port)
		cancel()
		if err == nil {
			m.failures[deployment.ID] = 0
			if deployment.Health == "" || deployment.Health == "unhealthy" {
				previous := deployment.Health
				updated, updateErr := m.store.UpdateDeployment(deployment.ID, func(r *DeploymentRecord) error {
					r.Health = "healthy"
					r.HealthError = ""
					return nil
				})
				if updateErr != nil {
					log.Printf("health: update %s: %v", deployment.ID, updateErr)
					continue
				}
				if previous == "unhealthy" {
					log.Printf("health: %s recovered on port %d", updated.Host, updated.Port)
					m.alert(parent, "App recovered: "+updated.Host,
						fmt.Sprintf("%s is healthy again on port %d.", updated.Host, updated.Port),
						"health-"+updated.ID)
				}
			}
			continue
		}

		m.failures[deployment.ID]++
		if m.failures[deployment.ID] < threshold {
			log.Printf("health: %s probe failed (%d/%d): %v", deployment.Host, m.failures[deployment.ID], threshold, err)
			continue
		}
		healthError := truncate(err.Error(), 300)
		if deployment.Health == "unhealthy" && deployment.HealthError == healthError {
			continue
		}
		wasHealthy := deployment.Health != "unhealthy"
		updated, updateErr := m.store.UpdateDeployment(deployment.ID, func(r *DeploymentRecord) error {
			r.Health = "unhealthy"
			r.HealthError = healthError
			return nil
		})
		if updateErr != nil {
			log.Printf("health: update %s: %v", deployment.ID, updateErr)
			continue
		}
		if wasHealthy {
			log.Printf("health: %s is unhealthy: %v", updated.Host, err)
			m.alert(parent, "App unhealthy: "+updated.Host,
				fmt.Sprintf("%s failed /healthz on port %d: %v", updated.Host, updated.Port, err),
				"health-"+updated.ID)
		}
	}
	for id := range m.failures {
		if !active[id] {
			delete(m.failures, id)
		}
	}
}

func (m *HealthMonitor) sendAlert(ctx context.Context, title, body, tag string) {
	if m.pushes != nil {
		pushCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		sent, failed, total := m.pushes.send(pushCtx, pushNotification{
			Title: title,
			Body:  body,
			URL:   "/",
			Tag:   tag,
		})
		cancel()
		if total > 0 {
			log.Printf("health: push %s sent=%d failed=%d total=%d", tag, sent, failed, total)
		}
	}
	emailCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := sendAlertEmail(emailCtx, m.cfg, title, body); err != nil {
		log.Printf("health: email alert failed: %v", err)
	}
}

func sendAlertEmail(ctx context.Context, cfg config, subject, text string) error {
	key, err := readSecret(cfg.secretsDir, "resend_api_key")
	if err != nil {
		return fmt.Errorf("Resend key is not available")
	}
	payload, _ := json.Marshal(map[string]any{
		"from":     cfg.fromEmail,
		"to":       []string{cfg.alertEmail},
		"reply_to": cfg.alertEmail,
		"subject":  "ele-a-be Hub: " + subject,
		"text":     text,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "ele-a-be-hub/"+version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("Resend is unreachable")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Resend returned HTTP %d: %s", resp.StatusCode, truncate(string(body), 200))
	}
	return nil
}
