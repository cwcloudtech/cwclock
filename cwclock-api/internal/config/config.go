package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"cwclock-api/internal/models"
	"cwclock-api/internal/utils"
)

type Config struct {
	Port                     string
	DatabaseURL              string
	JWTSecret                string
	MaxWorkers               int
	PostgresPoolSize         int
	CorsEnabled              bool
	CorsAllowedOrigins       []string
	Version                  string
	ManifestPath             string
	OtelEndpoint             string
	OtelProto                string
	MaxImageSize             int64
	MaxReportSize            int
	MailLimit                int
	APIBaseURL               string
	UIBaseURL                string
	OIDCGoogleClientID       string
	OIDCGoogleClientSecret   string
	OIDCGithubClientID       string
	OIDCGithubClientSecret   string
	OIDCKeycloakBaseURL      string
	OIDCKeycloakClientID     string
	OIDCKeycloakClientSecret string
	OIDCKeycloakGroups       []string
	CWCloudAPIURL            string
	CWCloudAPIKey            string
	CWCloudContactFormID     string
	EmailFrom                string
	ConfirmationEmailTTL     time.Duration
	ActivationMode           string
	// DiscordToken is the {id}/{token} of a Discord Slack-compatible webhook; blank
	// or "changeit" disables every Discord notification. IPInfoToken is an optional
	// ipinfo.io token for visitor geo enrichment (ip-api.com needs none).
	DiscordToken string
	// SlackToken is the T.../B.../... of a Slack incoming webhook, independent of
	// Discord: with both, each notice goes to both. Same way to disable it.
	SlackToken  string
	IPInfoToken string
	// AI-assistant downloadable files (reports / invoices the agent generates as PDFs).
	// AIDownloadDir is the base folder they're written under, one random sub-folder
	// per file; AIDownloadTTL is how long a generated file (and its download link)
	// stays usable before the background sweeper removes it; AIDownloadMaxBytes caps a
	// single generated file.
	AIDownloadDir      string
	AIDownloadTTL      time.Duration
	AIDownloadMaxBytes int64
	// AIDownloadSweep is how often the background purge job runs (deleting files
	// past their TTL); logged, not notified.
	AIDownloadSweep time.Duration
	// AIDownloadStorage is where the generated files go: "disk" (default,
	// AIDownloadDir) or "s3" (the AIDownloadS3* bucket, so that every replica
	// serves a link another one created). s3 is only used when the bucket and the
	// keys are set; otherwise the API warns once and keeps the disk.
	AIDownloadStorage     string
	AIDownloadS3Endpoint  string // empty = AWS for the region
	AIDownloadS3Region    string
	AIDownloadS3Bucket    string
	AIDownloadS3AccessKey string
	AIDownloadS3SecretKey string
	AIDownloadS3Prefix    string
	AIDownloadS3PathStyle bool
	// AIToolKeyTTL is the lifetime of the short-lived ai-agent-* API key the
	// assistant mints per prompt for its cwclock_api tool (deleted as soon as the
	// answer is settled; the TTL only bounds a key whose deletion failed).
	AIToolKeyTTL time.Duration
}

// defaultMaxImageSize is applied when CWCLOCK_MAX_IMAGE_SIZE is unset or
// isn't a parsable number of bytes.
const defaultMaxImageSize int64 = 2 * 1024 * 1024

// defaultMaxReportSize is applied when CWCLOCK_MAX_REPORT_SIZE is unset or
// isn't a parsable number of entries; it caps how many time entries a single
// report/export or invoice generation may cover.
const defaultMaxReportSize int = 5000

// defaultConfirmationEmailExpirationHours is applied when
// CWCLOCK_CONFIRMATION_EMAIL_EXPIRATION is unset or isn't a parsable number
// of hours; it bounds how long an account-confirmation or password-reset
// link emailed to a user stays usable.
const defaultConfirmationEmailExpirationHours int = 24

// defaultMailLimit is applied when CWCLOCK_LIMIT_MAIL is unset or isn't a
// parsable number; it caps how many invoice/export-job emails a non-
// superuser-owned organization may send per calendar month (ai-instruct-83).
const defaultMailLimit int = 100

// AI-assistant download defaults (ai-instruct-132 follow-up). The files the
// assistant generates (report/invoice PDFs) are short-lived: kept only long
// enough for the user to click the link the agent posts.
const (
	defaultAIDownloadDir            = "storage"
	defaultAIDownloadTTL            = 30 * time.Minute
	defaultAIDownloadSweep          = 5 * time.Minute
	defaultAIDownloadMaxBytes int64 = 25 * 1024 * 1024
	// defaultAIToolKeyTTLHours applies when CWCLOCK_AI_TOOL_KEY_TTL_HOURS is unset or
	// isn't a positive number of hours.
	defaultAIToolKeyTTLHours = 2
)

func Load() Config {
	user := os.Getenv("POSTGRES_USER")
	pass := os.Getenv("POSTGRES_PASSWORD")
	host := os.Getenv("POSTGRES_HOST")
	port := utils.GetEnv("POSTGRES_PORT", "5432")
	db := os.Getenv("POSTGRES_DB")
	sslmode := utils.GetEnv("POSTGRES_SSLMODE", "disable")
	allowedOrigins := utils.GetEnv("CWCLOCK_CORS_ALLOWED_ORIGINS", "*")

	maxWorkers, err := strconv.Atoi(utils.GetEnv("MAX_WORKERS", "5"))
	if err != nil || maxWorkers <= 0 {
		maxWorkers = 5
	}

	postgresPoolSize, err := strconv.Atoi(utils.GetEnv("POSTGRES_POOL_SIZE", "5"))
	if err != nil || postgresPoolSize <= 0 {
		postgresPoolSize = 5
	}

	maxImageSize, err := strconv.ParseInt(os.Getenv("CWCLOCK_MAX_IMAGE_SIZE"), 10, 64)
	if err != nil || maxImageSize <= 0 {
		maxImageSize = defaultMaxImageSize
	}

	maxReportSize, err := strconv.Atoi(os.Getenv("CWCLOCK_MAX_REPORT_SIZE"))
	if err != nil || maxReportSize <= 0 {
		maxReportSize = defaultMaxReportSize
	}

	activationMode := utils.GetEnv("CWCLOCK_ACTIVATION_MODE", models.ActivationModeAdmin)
	if !models.IsValidActivationMode(activationMode) {
		activationMode = models.ActivationModeAdmin
	}

	confirmationEmailExpirationHours, err := strconv.Atoi(os.Getenv("CWCLOCK_CONFIRMATION_EMAIL_EXPIRATION"))
	if err != nil || confirmationEmailExpirationHours <= 0 {
		confirmationEmailExpirationHours = defaultConfirmationEmailExpirationHours
	}

	mailLimit, err := strconv.Atoi(os.Getenv("CWCLOCK_LIMIT_MAIL"))
	if err != nil || mailLimit <= 0 {
		mailLimit = defaultMailLimit
	}

	aiDownloadTTL, err := time.ParseDuration(strings.TrimSpace(os.Getenv("CWCLOCK_AI_DOWNLOAD_TTL")))
	if err != nil || aiDownloadTTL <= 0 {
		aiDownloadTTL = defaultAIDownloadTTL
	}

	aiDownloadMaxBytes, err := strconv.ParseInt(os.Getenv("CWCLOCK_AI_DOWNLOAD_MAX_BYTES"), 10, 64)
	if err != nil || aiDownloadMaxBytes <= 0 {
		aiDownloadMaxBytes = defaultAIDownloadMaxBytes
	}

	aiDownloadSweep, err := time.ParseDuration(strings.TrimSpace(os.Getenv("CWCLOCK_AI_DOWNLOAD_SWEEP_INTERVAL")))
	if err != nil || aiDownloadSweep <= 0 {
		aiDownloadSweep = defaultAIDownloadSweep
	}

	aiToolKeyTTLHours, err := strconv.ParseFloat(strings.TrimSpace(utils.GetEnv("CWCLOCK_AI_TOOL_KEY_TTL_HOURS", "2")), 64)
	if err != nil || aiToolKeyTTLHours <= 0 {
		aiToolKeyTTLHours = defaultAIToolKeyTTLHours
	}

	return Config{
		Port:                     utils.GetEnv("PORT", "8080"),
		DatabaseURL:              fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s", user, pass, host, port, db, sslmode),
		JWTSecret:                os.Getenv("JWT_SECRET"),
		MaxWorkers:               maxWorkers,
		PostgresPoolSize:         postgresPoolSize,
		CorsEnabled:              utils.IsTrue(os.Getenv("CWCLOCK_CORS_ENABLED")),
		CorsAllowedOrigins:       strings.Split(allowedOrigins, ","),
		Version:                  versionFromManifest(utils.GetEnv("CWCLOCK_MANIFEST_PATH", "manifest.json"), utils.GetEnv("APP_VERSION", "1.0.0")),
		ManifestPath:             utils.GetEnv("CWCLOCK_MANIFEST_PATH", "manifest.json"),
		OtelEndpoint:             os.Getenv("CWCLOCK_OTEL_ENDPOINT"),
		OtelProto:                utils.GetEnv("CWCLOCK_OTEL_PROTO", "otlp/grpc"),
		MaxImageSize:             maxImageSize,
		MaxReportSize:            maxReportSize,
		MailLimit:                mailLimit,
		APIBaseURL:               utils.GetBaseUrlFromEnvWithFallback("CWCLOCK_API_URL", "http://localhost:8080"),
		UIBaseURL:                utils.GetBaseUrlFromEnvWithFallback("CWCLOCK_UI_URL", "http://localhost:3000"),
		OIDCGoogleClientID:       os.Getenv("CWCLOCK_OIDC_GOOGLE_CLIENT_ID"),
		OIDCGoogleClientSecret:   os.Getenv("CWCLOCK_OIDC_GOOGLE_CLIENT_SECRET"),
		OIDCGithubClientID:       os.Getenv("CWCLOCK_OIDC_GITHUB_CLIENT_ID"),
		OIDCGithubClientSecret:   os.Getenv("CWCLOCK_OIDC_GITHUB_CLIENT_SECRET"),
		OIDCKeycloakBaseURL:      utils.GetBaseUrlFromEnv("CWCLOCK_OIDC_KEYCLOAK_BASE_URL"),
		OIDCKeycloakClientID:     os.Getenv("CWCLOCK_OIDC_KEYCLOAK_CLIENT_ID"),
		OIDCKeycloakClientSecret: os.Getenv("CWCLOCK_OIDC_KEYCLOAK_CLIENT_SECRET"),
		OIDCKeycloakGroups:       utils.SplitList(os.Getenv("CWCLOCK_OIDC_KEYCLOAK_GROUPS")),
		CWCloudAPIURL:            utils.GetBaseUrlFromEnvWithFallback("CWCLOUD_API_URL", "https://api.cwcloud.tech"),
		CWCloudAPIKey:            os.Getenv("CWCLOUD_API_KEY"),
		CWCloudContactFormID:     os.Getenv("CWCLOUD_CONTACT_FORM_ID"),
		EmailFrom:                utils.GetEnv("CWCLOCK_MAIL_FROM", "noreply@cwcloud.tech"),
		ConfirmationEmailTTL:     time.Duration(confirmationEmailExpirationHours) * time.Hour,
		ActivationMode:           activationMode,
		DiscordToken:             os.Getenv("DISCORD_TOKEN"),
		SlackToken:               os.Getenv("SLACK_TOKEN"),
		IPInfoToken:              os.Getenv("CWCLOCK_IPINFO_TOKEN"),
		AIDownloadDir:            utils.GetEnv("CWCLOCK_AI_DOWNLOAD_DIR", defaultAIDownloadDir),
		AIDownloadTTL:            aiDownloadTTL,
		AIDownloadMaxBytes:       aiDownloadMaxBytes,
		AIDownloadSweep:          aiDownloadSweep,
		AIDownloadStorage:        strings.ToLower(strings.TrimSpace(utils.GetEnv("CWCLOCK_AI_DOWNLOAD_STORAGE", "disk"))),
		AIDownloadS3Endpoint:     strings.TrimSpace(utils.GetEnv("CWCLOCK_AI_DOWNLOAD_S3_ENDPOINT", "")),
		AIDownloadS3Region:       strings.TrimSpace(utils.GetEnv("CWCLOCK_AI_DOWNLOAD_S3_REGION", "us-east-1")),
		AIDownloadS3Bucket:       strings.TrimSpace(utils.GetEnv("CWCLOCK_AI_DOWNLOAD_S3_BUCKET", "")),
		AIDownloadS3AccessKey:    strings.TrimSpace(utils.GetEnv("CWCLOCK_AI_DOWNLOAD_S3_ACCESS_KEY", "")),
		AIDownloadS3SecretKey:    strings.TrimSpace(utils.GetEnv("CWCLOCK_AI_DOWNLOAD_S3_SECRET_KEY", "")),
		AIDownloadS3Prefix:       utils.GetEnv("CWCLOCK_AI_DOWNLOAD_S3_PREFIX", "cwclock/ai-downloads/"),
		AIDownloadS3PathStyle:    strings.EqualFold(strings.TrimSpace(utils.GetEnv("CWCLOCK_AI_DOWNLOAD_S3_PATH_STYLE", "false")), "true"),
		AIToolKeyTTL:             time.Duration(aiToolKeyTTLHours * float64(time.Hour)),
	}
}

// versionFromManifest reads the version field from the manifest JSON file at
// path. Falls back to fallback if the file cannot be read or parsed.
func versionFromManifest(path, fallback string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return fallback
	}
	var m struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &m); err != nil || utils.IsBlank(m.Version) {
		return fallback
	}
	return m.Version
}
