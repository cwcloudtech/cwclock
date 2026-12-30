package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"runtime"

	"github.com/go-webauthn/webauthn/webauthn"

	"cwclock-api/internal/aidownload"
	"cwclock-api/internal/config"
	"cwclock-api/internal/contact"
	"cwclock-api/internal/db"
	"cwclock-api/internal/email"
	"cwclock-api/internal/enrich"
	"cwclock-api/internal/handlers"
	"cwclock-api/internal/metrics"
	"cwclock-api/internal/middleware"
	"cwclock-api/internal/netdial"
	"cwclock-api/internal/notify"
	"cwclock-api/internal/oidc"
	"cwclock-api/internal/router"
	"cwclock-api/internal/scheduler"
	"cwclock-api/internal/store"
	"cwclock-api/internal/telemetry"
	"cwclock-api/internal/utils"
)

// mfaIssuer is the "issuer" shown by authenticator apps (Google
// Authenticator, etc.) next to an enrolled TOTP entry.
const mfaIssuer = "CWClock"

func main() {
	netdial.Install() // outgoing calls fall back to IPv4

	cfg := config.Load()
	runtime.GOMAXPROCS(cfg.MaxWorkers)

	ctx := context.Background()

	tel, err := telemetry.Setup(ctx, telemetry.Config{
		Endpoint: cfg.OtelEndpoint,
		Proto:    cfg.OtelProto,
		Version:  cfg.Version,
	})
	if err != nil {
		panic(err)
	}
	defer func() { _ = tel.Shutdown(context.Background()) }()

	pool, err := db.Connect(ctx, cfg.DatabaseURL, cfg.PostgresPoolSize)
	if err != nil {
		tel.Logger.Error("failed to connect to database", "error", err)
		panic(err)
	}
	defer pool.Close()

	userStore := store.NewUserStore(pool)
	countryStore := store.NewCountryStore(pool)
	currencyStore := store.NewCurrencyStore(pool)
	fieldStore := store.NewFieldStore(pool)
	orgStore := store.NewOrgStore(pool, countryStore)
	clientStore := store.NewClientStore(pool)
	projectStore := store.NewProjectStore(pool)
	taskStore := store.NewTaskStore(pool)
	timeEntryStore := store.NewTimeEntryStore(pool)
	additionalCostStore := store.NewAdditionalCostStore(pool)
	holidayStore := store.NewHolidayStore(pool)
	apiKeyStore := store.NewApiKeyStore(pool)
	invoiceStore := store.NewInvoiceStore(pool)
	webauthnCredStore := store.NewWebAuthnCredentialStore(pool)
	exportJobStore := store.NewExportJobStore(pool)
	mailCounterStore := store.NewMailCounterStore(pool)
	auditStore := store.NewAuditStore(pool)
	sessionStore := store.NewSessionStore(pool)
	aiStore := store.NewAIStore(pool)

	mailer := email.NewSender(cfg.CWCloudAPIURL, cfg.CWCloudAPIKey, cfg.EmailFrom, cfg.APIBaseURL)

	// Discord notifications (sign-in/out, bans, creations, cron, errors) + visitor
	// geo enrichment. Both are best-effort and disabled (no-ops) without their config.
	notifier := notify.New(cfg.DiscordToken, cfg.SlackToken)
	enricher := enrich.NewGeo(cfg.IPInfoToken).Enrich

	// A deduped "[BAN] :rotating_light:" alert when a banned IP/user keeps hitting
	// the API, and an "[ERROR] :fire:" alert on every 5xx. Nil (disabled) without a webhook.
	var banAlerter *middleware.BanAlerter
	var onServerError middleware.ErrorFunc
	if notifier.Enabled() {
		banAlerter = middleware.NewBanAlerter(func(ctx context.Context, text string) {
			_ = notifier.SendText(ctx, text)
		})
		onServerError = func(method, route string, status int, cid, detail string) {
			if detail == "" {
				detail = "(no detail)"
			}
			go func() {
				_ = notifier.SendText(context.Background(),
					fmt.Sprintf("[ERROR] :fire: %d on %s %s, cid = %s : %s", status, method, route, cid, detail))
			}()
		}
	}

	rpID := cfg.UIBaseURL
	if u, err := url.Parse(cfg.UIBaseURL); err == nil && utils.IsNotBlank(u.Hostname()) {
		rpID = u.Hostname()
	}

	waInstance, err := webauthn.New(&webauthn.Config{
		RPID:          rpID,
		RPDisplayName: mfaIssuer,
		RPOrigins:     []string{cfg.UIBaseURL},
	})

	if err != nil {
		tel.Logger.Error("failed to configure WebAuthn", "error", err)
		panic(err)
	}

	userHandler := handlers.NewUserHandler(userStore, webauthnCredStore, auditStore, cfg.JWTSecret, cfg.MaxImageSize, cfg.ActivationMode, mailer, cfg.APIBaseURL, cfg.UIBaseURL, cfg.ConfirmationEmailTTL).
		WithConn(sessionStore, enricher, notifier)
	orgHandler := handlers.NewOrganizationHandler(orgStore, userStore, countryStore, currencyStore, auditStore, cfg.MaxImageSize).WithNotifier(notifier)
	clientHandler := handlers.NewClientHandler(clientStore, orgStore, countryStore, auditStore).WithNotifier(notifier)
	projectHandler := handlers.NewProjectHandler(projectStore, clientStore, auditStore).WithNotifier(notifier)
	taskHandler := handlers.NewTaskHandler(taskStore, projectStore, auditStore).WithNotifier(notifier)
	timeEntryHandler := handlers.NewTimeEntryHandler(timeEntryStore, auditStore).WithNotifier(notifier)
	adminHandler := handlers.NewAdminHandler(userStore, webauthnCredStore, auditStore, cfg.MaxImageSize)
	mfaHandler := handlers.NewMFAHandler(userStore, webauthnCredStore, auditStore, cfg.JWTSecret, cfg.ActivationMode, waInstance, mfaIssuer).
		WithConn(sessionStore, enricher, notifier)
	importHandler := handlers.NewImportHandler(userStore, clientStore, projectStore, timeEntryStore, auditStore)
	reportHandler := handlers.NewReportHandler(orgStore, clientStore, projectStore, timeEntryStore, userStore, cfg.MaxReportSize)
	apiKeyHandler := handlers.NewApiKeyHandler(apiKeyStore, auditStore)
	configHandler := handlers.NewConfigHandler(orgStore, cfg.APIBaseURL)
	invoiceHandler := handlers.NewInvoiceHandler(invoiceStore, orgStore, clientStore, projectStore, timeEntryStore, additionalCostStore, userStore, cfg.MaxReportSize, mailer, reportHandler, mailCounterStore, cfg.MailLimit).WithNotifier(notifier)
	additionalCostHandler := handlers.NewAdditionalCostHandler(additionalCostStore, clientStore, auditStore).WithNotifier(notifier)
	currencyHandler := handlers.NewCurrencyHandler(currencyStore)
	countryHandler := handlers.NewCountryHandler(countryStore)
	fieldHandler := handlers.NewFieldHandler(fieldStore)
	oidcProviders := oidc.BuildProviders(cfg)
	oidcHandler := handlers.NewOIDCHandler(oidcProviders, userStore, webauthnCredStore, auditStore, cfg.JWTSecret, cfg.APIBaseURL, cfg.UIBaseURL, cfg.OIDCKeycloakGroups, cfg.ActivationMode).
		WithConn(sessionStore, enricher, notifier)
	contactHandler := handlers.NewContactHandler(contact.New(cfg.CWCloudAPIURL, cfg.CWCloudContactFormID)).WithNotifier(notifier)

	exportReportGenerator := handlers.NewExportReportGenerator(reportHandler, invoiceStore)
	exportDelivery := handlers.NewExportDeliveryService(mailer, orgStore, mailCounterStore, cfg.MailLimit)
	exportScheduler := scheduler.NewExportJobScheduler(exportJobStore, exportReportGenerator, exportDelivery).WithNotifier(notifier)
	if err := exportScheduler.Start(ctx); err != nil {
		tel.Logger.Error("failed to start export job scheduler", "error", err)
		panic(err)
	}
	defer exportScheduler.Stop()
	exportJobHandler := handlers.NewExportJobHandler(exportJobStore, exportScheduler, auditStore)
	calendarFeedHandler := handlers.NewCalendarFeedHandler(userStore, timeEntryStore, projectStore, clientStore, auditStore, cfg.APIBaseURL)
	ipBanHandler := handlers.NewIPBanHandler(sessionStore).WithNotifier(notifier)

	// The AI assistant (ai-instruct-132). The cwclock_api tool calls this very API
	// over the loopback (never through the corporate proxy or the public URL), as the
	// signed-in user, so its own Auth/OrgMembership/RequireRole gates decide what the
	// model may read or generate. A report/invoice PDF it generates is parked in the
	// download store (served from the public API URL, swept on a TTL) so the agent
	// can hand the user a clickable link.
	aiDownloadStore := aidownload.New(cfg.AIDownloadDir, cfg.AIDownloadTTL, cfg.AIDownloadSweep, cfg.AIDownloadMaxBytes, cfg.APIBaseURL, tel.Logger)
	if cfg.AIDownloadStorage == "s3" {
		bucket := &aidownload.S3{
			Endpoint: cfg.AIDownloadS3Endpoint, Region: cfg.AIDownloadS3Region, Bucket: cfg.AIDownloadS3Bucket,
			AccessKey: cfg.AIDownloadS3AccessKey, SecretKey: cfg.AIDownloadS3SecretKey,
			Prefix: cfg.AIDownloadS3Prefix, PathStyle: cfg.AIDownloadS3PathStyle,
		}
		if bucket.Configured() {
			aiDownloadStore.Remote = func(context.Context) aidownload.Remote { return bucket }
			tel.Logger.Info("ai downloads stored in S3", "bucket", cfg.AIDownloadS3Bucket, "prefix", cfg.AIDownloadS3Prefix)
		} else {
			tel.Logger.Warn("CWCLOCK_AI_DOWNLOAD_STORAGE=s3 but CWCLOCK_AI_DOWNLOAD_S3_BUCKET/_ACCESS_KEY/_SECRET_KEY are not all set: ai downloads stay on disk")
		}
	}
	go aiDownloadStore.StartSweeper(ctx)
	aiHandler := handlers.NewAIHandler(aiStore, userStore, orgStore, fmt.Sprintf("http://127.0.0.1:%s", cfg.Port), aiDownloadStore, auditStore).WithNotifier(notifier).
		WithToolKeys(apiKeyStore, cfg.AIToolKeyTTL).WithVersion(cfg.Version).
		WithExternalPrompt(apiKeyStore, cfg.APIBaseURL)
	aiDownloadHandler := handlers.NewAIDownloadHandler(aiDownloadStore)
	holidayHandler := handlers.NewHolidayHandler(holidayStore, auditStore)
	workingDayHandler := handlers.NewWorkingDayHandler(timeEntryStore, clientStore, orgStore, projectStore, holidayStore, auditStore).WithNotifier(notifier)

	met, err := metrics.Setup(ctx, metrics.Config{
		Endpoint: cfg.OtelEndpoint,
		Proto:    cfg.OtelProto,
		Version:  cfg.Version,
	}, orgStore, clientStore, projectStore, timeEntryStore)
	if err != nil {
		tel.Logger.Error("failed to set up metrics", "error", err)
		panic(err)
	}
	defer func() { _ = met.Shutdown(context.Background()) }()

	// Audit events are counted on the same meter as everything else, so they
	// land on both /metrics and the OTLP endpoint. Wired here rather than
	// through the constructor because metrics.Setup needs the stores to build
	// its gauges - the store necessarily exists first - and this runs before
	// the server starts serving, so nothing can record an entry in between.
	auditStore.SetObserver(met.RecordAudit)

	r := router.New(
		userHandler, orgHandler, clientHandler, projectHandler, taskHandler, timeEntryHandler, reportHandler, adminHandler, mfaHandler, importHandler, apiKeyHandler, configHandler, invoiceHandler,
		currencyHandler, countryHandler, fieldHandler, oidcHandler, contactHandler, exportJobHandler, calendarFeedHandler, aiHandler, aiDownloadHandler,
		holidayHandler, workingDayHandler,
		additionalCostHandler,
		orgStore, userStore, apiKeyStore, cfg.JWTSecret, cfg.ActivationMode, cfg.CorsEnabled, cfg.CorsAllowedOrigins, cfg.Version, cfg.ManifestPath,
		tel, met.Observe, met.Handler,
		sessionStore, ipBanHandler, enricher, banAlerter, onServerError,
	)

	// Announce the boot to Discord, the way shadai does: a "[START] :rocket:" so
	// the channel shows a deploy went through and which version is now up.
	// Best-effort and off the main path (a slow/failed webhook must never hold
	// up the listen).
	if notifier.Enabled() {
		go func() {
			_ = notifier.SendText(context.Background(),
				fmt.Sprintf("[START] :rocket: the cwclock API is up, version %s", cfg.Version))
		}()
	}

	tel.Logger.Info("server started", "port", cfg.Port)
	if err := http.ListenAndServe(":"+cfg.Port, r); err != nil {
		tel.Logger.Error("server stopped", "error", err)
		panic(err)
	}
}
