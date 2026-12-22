package metrics

import (
	"fmt"
	"strings"
	"time"

	"github.com/prometheus/common/model"
	"github.com/prometheus/prometheus/model/rulefmt"
	"gopkg.in/yaml.v3"
)

type ImportedAlertRule struct {
	Name        string
	Expr        string
	ForSeconds  int
	Severity    string
	Labels      map[string]string
	Annotations map[string]string
}

type ImportedScrapeTarget struct {
	Name            string
	Job             string
	URL             string
	IntervalSeconds int
	TimeoutSeconds  int
	Labels          map[string]string
}

type ImportedReceiver struct {
	Name   string
	Kind   string
	Target string
	Config map[string]any
}

type ImportedRoute struct {
	Receiver string
	Match    map[string]string
}

// ParsePrometheusRulesYAML parses Prometheus alerting/recording rule YAML using
// Prometheus's official rulefmt validator.
func ParsePrometheusRulesYAML(raw []byte) ([]ImportedAlertRule, []string, error) {
	groups, errs := rulefmt.Parse(raw, true, model.UTF8Validation, defaultParser, nil)
	if len(errs) > 0 {
		msgs := make([]string, 0, len(errs))
		for _, e := range errs {
			msgs = append(msgs, e.Error())
		}
		return nil, nil, fmt.Errorf("invalid rules YAML: %s", strings.Join(msgs, "; "))
	}
	var rules []ImportedAlertRule
	var warnings []string
	for _, g := range groups.Groups {
		for _, r := range g.Rules {
			if r.Record != "" {
				warnings = append(warnings, fmt.Sprintf("skipped recording rule %q (only alerting rules are imported)", r.Record))
				continue
			}
			if r.Alert == "" {
				continue
			}
			lbls := map[string]string{}
			for k, v := range g.Labels {
				lbls[k] = v
			}
			for k, v := range r.Labels {
				lbls[k] = v
			}
			sev := strings.ToLower(strings.TrimSpace(lbls["severity"]))
			if sev != "info" && sev != "warning" && sev != "critical" {
				sev = "warning"
			}
			ann := map[string]string{}
			for k, v := range r.Annotations {
				ann[k] = v
			}
			rules = append(rules, ImportedAlertRule{
				Name:        r.Alert,
				Expr:        strings.TrimSpace(r.Expr),
				ForSeconds:  int(time.Duration(r.For).Seconds()),
				Severity:    sev,
				Labels:      lbls,
				Annotations: ann,
			})
		}
	}
	return rules, warnings, nil
}

type promConfigDoc struct {
	Global struct {
		ScrapeInterval string `yaml:"scrape_interval"`
		ScrapeTimeout  string `yaml:"scrape_timeout"`
	} `yaml:"global"`
	ScrapeConfigs []struct {
		JobName        string `yaml:"job_name"`
		MetricsPath    string `yaml:"metrics_path"`
		Scheme         string `yaml:"scheme"`
		ScrapeInterval string `yaml:"scrape_interval"`
		ScrapeTimeout  string `yaml:"scrape_timeout"`
		StaticConfigs  []struct {
			Targets []string          `yaml:"targets"`
			Labels  map[string]string `yaml:"labels"`
		} `yaml:"static_configs"`
		FileSDConfigs   []any `yaml:"file_sd_configs"`
		DNSSDConfigs    []any `yaml:"dns_sd_configs"`
		DockerSDConfigs []any `yaml:"docker_sd_configs"`
	} `yaml:"scrape_configs"`
}

func parsePromDuration(raw string, fallback int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	if d, err := model.ParseDuration(raw); err == nil {
		s := int(time.Duration(d).Seconds())
		if s > 0 {
			return s
		}
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return int(d.Seconds())
	}
	return fallback
}

// ParsePrometheusScrapeYAML extracts static_configs scrape targets from a
// Prometheus configuration file.
func ParsePrometheusScrapeYAML(raw []byte) ([]ImportedScrapeTarget, []string, error) {
	var doc promConfigDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, nil, fmt.Errorf("invalid prometheus scrape YAML: %w", err)
	}
	defaultInterval := parsePromDuration(doc.Global.ScrapeInterval, 30)
	defaultTimeout := parsePromDuration(doc.Global.ScrapeTimeout, 10)
	var targets []ImportedScrapeTarget
	var warnings []string
	for _, sc := range doc.ScrapeConfigs {
		job := strings.TrimSpace(sc.JobName)
		if job == "" {
			warnings = append(warnings, "skipped scrape_config with empty job_name")
			continue
		}
		if len(sc.FileSDConfigs) > 0 || len(sc.DNSSDConfigs) > 0 || len(sc.DockerSDConfigs) > 0 {
			warnings = append(warnings, fmt.Sprintf("job %q has dynamic service discovery entries that must be converted to explicit targets", job))
		}
		scheme := strings.ToLower(strings.TrimSpace(sc.Scheme))
		if scheme == "" {
			scheme = "http"
		}
		if scheme != "http" && scheme != "https" {
			warnings = append(warnings, fmt.Sprintf("job %q uses unsupported scheme %q; skipped", job, scheme))
			continue
		}
		mpath := strings.TrimSpace(sc.MetricsPath)
		if mpath == "" {
			mpath = "/metrics"
		}
		if !strings.HasPrefix(mpath, "/") {
			mpath = "/" + mpath
		}
		interval := parsePromDuration(sc.ScrapeInterval, defaultInterval)
		if interval < 5 {
			interval = 5
		}
		if interval > 3600 {
			interval = 3600
		}
		timeout := parsePromDuration(sc.ScrapeTimeout, defaultTimeout)
		if timeout < 1 {
			timeout = 1
		}
		if timeout > 120 {
			timeout = 120
		}
		for _, grp := range sc.StaticConfigs {
			for _, addr := range grp.Targets {
				addr = strings.TrimSpace(addr)
				if addr == "" {
					continue
				}
				u := addr
				if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
					u = scheme + "://" + addr + mpath
				}
				lbls := map[string]string{}
				for k, v := range grp.Labels {
					lbls[k] = v
				}
				targets = append(targets, ImportedScrapeTarget{
					Name:            fmt.Sprintf("%s (%s)", job, addr),
					Job:             job,
					URL:             u,
					IntervalSeconds: interval,
					TimeoutSeconds:  timeout,
					Labels:          lbls,
				})
			}
		}
	}
	return targets, warnings, nil
}

type alertmanagerDoc struct {
	Route *struct {
		Receiver string            `yaml:"receiver"`
		Match    map[string]string `yaml:"match"`
		Routes   []struct {
			Receiver string            `yaml:"receiver"`
			Match    map[string]string `yaml:"match"`
		} `yaml:"routes"`
	} `yaml:"route"`
	Receivers []struct {
		Name           string `yaml:"name"`
		WebhookConfigs []struct {
			URL string `yaml:"url"`
		} `yaml:"webhook_configs"`
		SlackConfigs []struct {
			APIURL  string `yaml:"api_url"`
			Channel string `yaml:"channel"`
		} `yaml:"slack_configs"`
		DiscordConfigs []struct {
			WebhookURL string `yaml:"webhook_url"`
		} `yaml:"discord_configs"`
		TelegramConfigs []struct {
			BotToken string `yaml:"bot_token"`
			ChatID   any    `yaml:"chat_id"`
		} `yaml:"telegram_configs"`
		EmailConfigs []struct {
			To string `yaml:"to"`
		} `yaml:"email_configs"`
		PagerDutyConfigs []any `yaml:"pagerduty_configs"`
		OpsgenieConfigs  []any `yaml:"opsgenie_configs"`
	} `yaml:"receivers"`
}

// ParseAlertmanagerYAML maps supported Alertmanager receivers and simple route
// matchers without echoing secret URLs or tokens in warnings.
func ParseAlertmanagerYAML(raw []byte) ([]ImportedReceiver, []ImportedRoute, []string, error) {
	var doc alertmanagerDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, nil, nil, fmt.Errorf("invalid alertmanager YAML: %w", err)
	}
	var receivers []ImportedReceiver
	var warnings []string
	for _, r := range doc.Receivers {
		if r.Name == "" {
			continue
		}
		mapped := false
		for _, w := range r.WebhookConfigs {
			if w.URL != "" {
				receivers = append(receivers, ImportedReceiver{Name: r.Name, Kind: "webhook", Target: w.URL})
				mapped = true
			}
		}
		for _, s := range r.SlackConfigs {
			if s.APIURL != "" {
				receivers = append(receivers, ImportedReceiver{Name: r.Name, Kind: "slack", Target: s.APIURL})
				mapped = true
			}
		}
		for _, d := range r.DiscordConfigs {
			if d.WebhookURL != "" {
				receivers = append(receivers, ImportedReceiver{Name: r.Name, Kind: "discord", Target: d.WebhookURL})
				mapped = true
			}
		}
		for _, tg := range r.TelegramConfigs {
			if tg.BotToken != "" && tg.ChatID != nil {
				receivers = append(receivers, ImportedReceiver{Name: r.Name, Kind: "telegram", Target: fmt.Sprint(tg.ChatID), Config: map[string]any{"botToken": tg.BotToken}})
				mapped = true
			}
		}
		for _, em := range r.EmailConfigs {
			if em.To != "" {
				receivers = append(receivers, ImportedReceiver{Name: r.Name, Kind: "email", Target: em.To})
				mapped = true
			}
		}
		if len(r.PagerDutyConfigs) > 0 {
			warnings = append(warnings, fmt.Sprintf("receiver %q uses pagerduty_configs which is not supported yet", r.Name))
		}
		if len(r.OpsgenieConfigs) > 0 {
			warnings = append(warnings, fmt.Sprintf("receiver %q uses opsgenie_configs which is not supported yet", r.Name))
		}
		if !mapped {
			warnings = append(warnings, fmt.Sprintf("receiver %q had no supported destination", r.Name))
		}
	}
	var routes []ImportedRoute
	if doc.Route != nil {
		if doc.Route.Receiver != "" {
			routes = append(routes, ImportedRoute{Receiver: doc.Route.Receiver, Match: doc.Route.Match})
		}
		for _, sr := range doc.Route.Routes {
			if sr.Receiver != "" {
				routes = append(routes, ImportedRoute{Receiver: sr.Receiver, Match: sr.Match})
			}
		}
	}
	return receivers, routes, warnings, nil
}
