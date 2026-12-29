package router

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"

	"cwclock-api/internal/handlers"
	"cwclock-api/internal/middleware"
	"cwclock-api/internal/models"
	"cwclock-api/internal/openapi"
	"cwclock-api/internal/store"
	"cwclock-api/internal/telemetry"
)

func New(
	userHandler *handlers.UserHandler,
	orgHandler *handlers.OrganizationHandler,
	clientHandler *handlers.ClientHandler,
	projectHandler *handlers.ProjectHandler,
	taskHandler *handlers.TaskHandler,
	timeEntryHandler *handlers.TimeEntryHandler,
	reportHandler *handlers.ReportHandler,
	adminHandler *handlers.AdminHandler,
	mfaHandler *handlers.MFAHandler,
	importHandler *handlers.ImportHandler,
	apiKeyHandler *handlers.ApiKeyHandler,
	configHandler *handlers.ConfigHandler,
	invoiceHandler *handlers.InvoiceHandler,
	currencyHandler *handlers.CurrencyHandler,
	countryHandler *handlers.CountryHandler,
	fieldHandler *handlers.FieldHandler,
	oidcHandler *handlers.OIDCHandler,
	contactHandler *handlers.ContactHandler,
	exportJobHandler *handlers.ExportJobHandler,
	calendarFeedHandler *handlers.CalendarFeedHandler,
	aiHandler *handlers.AIHandler,
	aiDownloadHandler *handlers.AIDownloadHandler,
	holidayHandler *handlers.HolidayHandler,
	workingDayHandler *handlers.WorkingDayHandler,
	additionalCostHandler *handlers.AdditionalCostHandler,
	orgs *store.OrgStore,
	users *store.UserStore,
	apiKeys middleware.ApiKeyVerifier,
	jwtSecret string,
	activationMode string,
	corsEnabled bool,
	corsAllowedOrigins []string,
	apiVersion string,
	manifestPath string,
	tel *telemetry.Providers,
	observe middleware.EndpointObserver,
	metricsHandler http.Handler,
	sessions middleware.VisitorStore,
	ipBanHandler *handlers.IPBanHandler,
	enricher middleware.Enricher,
	banAlerter *middleware.BanAlerter,
	onServerError middleware.ErrorFunc,
) http.Handler {
	r := chi.NewRouter()

	// Outermost, so the correlation id is settled before anything logs it: every
	// request carries an X-Cid (the caller's or a fresh one) on its context and
	// response, and every span + access-log line is tagged with it.
	r.Use(middleware.Correlation)

	// Spans + request logs (+ metrics, via observe) for every endpoint call, plus a
	// best-effort Discord [ERROR] alert on every 5xx (onServerError).
	r.Use(middleware.Instrument(tel.Tracer, tel.Logger, observe, onServerError))

	if corsEnabled {
		r.Use(cors.Handler(cors.Options{
			AllowedOrigins: corsAllowedOrigins,
			AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
			AllowedHeaders: []string{"Authorization", "Content-Type", "X-Api-Key", "X-Cid"},
			// Content-Disposition must be explicitly exposed, otherwise the
			// browser hides it from JS on cross-origin responses (like report
			// exports), so the frontend can't read the backend-provided
			// filename and falls back to a generic one. X-Cid is exposed so a
			// client can read back the correlation id the server settled on.
			ExposedHeaders: []string{"Content-Disposition", "X-Cid"},
		}))
	}

	// The IP ban guard sits in front of every route: a banned address is refused on
	// the login page and the public endpoints alike (403), and the visit is logged
	// here (anonymously, once a day). Mounted only when a session store is wired.
	if sessions != nil {
		r.Use(middleware.BanIP(sessions, enricher, banAlerter, jwtSecret, apiKeys))
	}

	r.Route("/v1", func(r chi.Router) {
		r.Get("/health", handlers.Health)
		r.Get("/manifest", handlers.NewManifestHandler(manifestPath))
		r.Get("/currencies", currencyHandler.List)
		r.Get("/countries", countryHandler.List)
		r.Get("/fields", fieldHandler.List)

		// Public contact form (no auth) - forwards to CWCloud's /v1/contactreq.
		r.Post("/contact", contactHandler.Create)

		// Public logo endpoints (no auth) - emails reference these by URL
		// instead of embedding an image as a data: URI, which mail clients and
		// email-sending APIs commonly strip from <img src> outright.
		r.Get("/assets/logo.png", handlers.AssetsLogo)
		r.Get("/organizations/{orgId}/logo", orgHandler.PublicLogo)

		// Public calendar-sharing feed (no auth): Outlook/Google Calendar poll
		// this URL directly once subscribed and can't send an Authorization
		// header, so the per-user secret token in the path is the only guard.
		r.Get("/calendar-feed/{token}", calendarFeedHandler.Feed)

		// Public download of a file the AI assistant generated (a report/invoice
		// PDF). No auth for the same reason as the feed above — a link clicked
		// from the chat sends no Authorization header — so the guard is the
		// unguessable capability in the id (`{userId}-ttl-{random}`) plus a short
		// TTL. Served only when the download store is wired.
		if aiDownloadHandler != nil {
			r.Get("/ai-downloads/{id}", aiDownloadHandler.Download)
		}

		r.Route("/oidc", func(r chi.Router) {
			r.Get("/", oidcHandler.ListProviders)
			r.Get("/callback", oidcHandler.FrontendCallback)
			r.Get("/{provider}/login", oidcHandler.Login)
			r.Get("/{provider}/callback", oidcHandler.Callback)
		})

		r.Route("/user", func(r chi.Router) {
			r.Get("/confirmation", userHandler.Confirm)
		})

		r.Route("/users", func(r chi.Router) {
			r.Post("/", userHandler.Register)
			r.Post("/login", userHandler.Login)
			r.Post("/forgot-password", userHandler.ForgotPassword)
			r.Post("/reset-password", userHandler.ResetPassword)

			// Finishing a password login gated by MFA (see
			// UserHandler.Login/models.MFAChallengeResponse): these carry
			// their own short-lived challenge/ceremony token instead of a
			// session, so they sit outside the Auth() middleware group below.
			r.Route("/login/mfa", func(r chi.Router) {
				r.Post("/totp", mfaHandler.LoginTOTP)
				r.Post("/webauthn/begin", mfaHandler.LoginWebAuthnBegin)
				r.Post("/webauthn/finish", mfaHandler.LoginWebAuthnFinish)
			})

			r.Group(func(r chi.Router) {
				r.Use(middleware.Auth(jwtSecret, apiKeys))
				r.Get("/me", userHandler.Me)

				// Signing out is audited, not enforced (see
				// UserHandler.Logout), so it sits next to /me rather than
				// behind RequireActiveUser: a disabled or banned account must
				// still be able to end its session.
				r.Post("/logout", userHandler.Logout)

				r.Group(func(r chi.Router) {
					r.Use(middleware.RequireActiveUser(users, activationMode, banAlerter))
					r.Put("/me", userHandler.UpdateProfile)
					r.Put("/me/picture", userHandler.UpdatePicture)
					r.Get("/search", userHandler.Search)

					r.Route("/me/api-keys", func(r chi.Router) {
						r.Get("/", apiKeyHandler.List)
						r.Post("/", apiKeyHandler.Create)
						r.Delete("/{id}", apiKeyHandler.Delete)
					})

					// A 2-hour API key for a Web CLI terminal (the cwclock CLI
					// in WebAssembly). Session-only, revoked when the modal
					// closes; its id comes back so the modal can delete it via
					// the api-keys route above.
					r.Post("/me/terminal-token", apiKeyHandler.TerminalToken)

					// Builds the downloadable CLI config file / QR code for an
					// API key, from a token the caller passes in - see
					// ConfigHandler for why this can't look one up by id. POST
					// with the token in the body (not GET+header/query) so
					// reverse proxies don't need a CORS exception for a
					// custom header (see ai-instruct-103).
					r.Route("/me/config", func(r chi.Router) {
						r.Post("/file", configHandler.File)
						r.Post("/qr", configHandler.QR)
					})

					r.Route("/me/calendar-feed", func(r chi.Router) {
						r.Get("/", calendarFeedHandler.Status)
						r.Post("/enable", calendarFeedHandler.Enable)
						r.Post("/disable", calendarFeedHandler.Disable)
						r.Post("/regenerate", calendarFeedHandler.Regenerate)
					})

					r.Route("/me/mfa", func(r chi.Router) {
						r.Get("/", mfaHandler.Status)
						r.Post("/totp/setup", mfaHandler.TOTPSetup)
						r.Post("/totp/confirm", mfaHandler.TOTPConfirm)
						r.Delete("/totp", mfaHandler.TOTPDisable)
						r.Post("/webauthn/register/begin", mfaHandler.WebAuthnRegisterBegin)
						r.Post("/webauthn/register/finish", mfaHandler.WebAuthnRegisterFinish)
						r.Delete("/webauthn/{credentialId}", mfaHandler.WebAuthnDelete)
					})
				})
			})
		})

		r.Route("/admin/users", func(r chi.Router) {
			r.Use(middleware.Auth(jwtSecret, apiKeys))
			r.Use(middleware.RequireActiveUser(users, activationMode, banAlerter))
			r.Use(middleware.RequireSuperuser(users))
			r.Get("/", adminHandler.ListUsers)
			r.Put("/{id}", adminHandler.UpdateUser)
			r.Delete("/{id}", adminHandler.DeleteUser)
			r.Post("/{id}/disable-mfa", adminHandler.DisableMFA)
			// Every address this account has connected from (IP administration).
			r.Get("/{id}/ips", ipBanHandler.UserIPs)
			// The organizations this account is a member of or has logged time
			// in - so an admin can answer "who is <id> and what do they work
			// on" without iterating every organization. Empty = no org.
			r.Get("/{id}/organizations", orgHandler.AdminUserOrganizations)
		})

		// IP administration (superuser): the address roster, ban counts, and the
		// ban/unban action. Gated the same way as the other superuser-only screens.
		r.Route("/admin/ip-bans", func(r chi.Router) {
			r.Use(middleware.Auth(jwtSecret, apiKeys))
			r.Use(middleware.RequireActiveUser(users, activationMode, banAlerter))
			r.Use(middleware.RequireSuperuser(users))
			r.Get("/", ipBanHandler.ListIPs)
			r.Get("/stats", ipBanHandler.Stats)
			r.Put("/", ipBanHandler.BanIP)
		})

		r.Route("/admin/organizations", func(r chi.Router) {
			r.Use(middleware.Auth(jwtSecret, apiKeys))
			r.Use(middleware.RequireActiveUser(users, activationMode, banAlerter))
			r.Use(middleware.RequireSuperuser(users))
			r.Get("/", orgHandler.AdminList)
		})

		// The audit trail spans every organization and names who did what, so
		// it's gated the same way as the other superuser-only screens - on
		// the route, which is the only place that can be trusted.
		r.Route("/admin/audit", func(r chi.Router) {
			r.Use(middleware.Auth(jwtSecret, apiKeys))
			r.Use(middleware.RequireActiveUser(users, activationMode, banAlerter))
			r.Use(middleware.RequireSuperuser(users))
			r.Get("/", adminHandler.Audit)
		})

		// Public-holiday decision table (superuser, deployment-wide): the
		// "Jours fériés" admin screen. Keyed by ISO country code; the
		// working-day resolver reads the same rows.
		r.Route("/admin/holidays", func(r chi.Router) {
			r.Use(middleware.Auth(jwtSecret, apiKeys))
			r.Use(middleware.RequireActiveUser(users, activationMode, banAlerter))
			r.Use(middleware.RequireSuperuser(users))
			r.Get("/", holidayHandler.List)
			r.Post("/", holidayHandler.Create)
			r.Put("/{id}", holidayHandler.Update)
			r.Delete("/{id}", holidayHandler.Delete)
		})

		// The AI assistant (ai-instruct-132): a user's model subscriptions
		// (connections) and who they share them with, plus the chat — answered
		// as an agent with cwclock's own API offered as a tool. Signed-in,
		// active users only; the chat spends the caller's own (or a shared)
		// subscription, there is no global provider key.
		// MCP server (Model Context Protocol): exposes the assistant's tool
		// (cwclock_api) and skills to an external LLM. MCPBearerKey first, so a
		// client sending its API key as "Authorization: Bearer" authenticates.
		r.Route("/ai/mcp", func(r chi.Router) {
			r.Use(handlers.MCPBearerKey)
			r.Use(middleware.Auth(jwtSecret, apiKeys))
			r.Use(middleware.RequireActiveUser(users, activationMode, banAlerter))
			r.Post("/", aiHandler.MCP)
			r.Get("/", aiHandler.MCPNoStream)
			r.Delete("/", aiHandler.MCPNoStream)
		})

		r.Route("/ai", func(r chi.Router) {
			r.Use(middleware.Auth(jwtSecret, apiKeys))
			r.Use(middleware.RequireActiveUser(users, activationMode, banAlerter))

			r.Get("/providers", aiHandler.Providers)
			r.Get("/shareable-emails", aiHandler.ShareableEmails)

			r.Route("/connections", func(r chi.Router) {
				r.Get("/", aiHandler.List)
				r.Post("/", aiHandler.Create)
				r.Post("/order", aiHandler.Reorder)
				// Test the connection (global/ai-instruct-3): the form's
				// values, unsaved, through one minimal model request.
				r.Post("/test", aiHandler.TestConnection)
				r.Put("/{id}", aiHandler.Update)
				r.Delete("/{id}", aiHandler.Delete)
				r.Get("/{id}/shares", aiHandler.ListShares)
				r.Post("/{id}/shares", aiHandler.Share)
				r.Delete("/{id}/shares/{userId}", aiHandler.Unshare)
			})

			r.Post("/chat", aiHandler.Chat)

			// The external prompt: gives a new API key in clear, for a session only.
			r.Get("/prompt-template", aiHandler.PromptTemplate)

			// CWAI external-adapter interface (ai-instruct-133): CWCloud spends
			// the caller's AI subscription (picked by the request's `adapter`
			// name, else the default) as a plain LLM gateway.
			r.Post("/cwcloud/adapter", aiHandler.CWCloudAdapter)

			r.Route("/conversations", func(r chi.Router) {
				r.Get("/", aiHandler.ListConversations)
				r.Delete("/", aiHandler.DeleteConversations)
				r.Get("/{id}", aiHandler.GetConversation)
			})
		})

		r.Route("/organizations", func(r chi.Router) {
			r.Use(middleware.Auth(jwtSecret, apiKeys))
			r.Use(middleware.RequireActiveUser(users, activationMode, banAlerter))
			r.Post("/", orgHandler.Create)
			r.Get("/", orgHandler.List)

			r.Route("/{orgId}", func(r chi.Router) {
				r.Use(middleware.OrgMembership(orgs, users))

				r.Get("/", orgHandler.Get)
				r.With(middleware.RequireRole(models.RoleOwner)).Patch("/", orgHandler.Update)
				r.With(middleware.RequireRole(models.RoleOwner)).Delete("/", orgHandler.Delete)
				r.With(middleware.RequireRole(models.RoleOwner)).Put("/owner", orgHandler.TransferOwnership)
				r.With(middleware.RequireRole(models.RoleOwner)).Patch("/external-connections", orgHandler.AddExternalConnection)
				r.With(middleware.RequireRole(models.RoleOwner)).Patch("/external-connections/{connectionId}", orgHandler.RemoveExternalConnection)

				r.Route("/members", func(r chi.Router) {
					r.Get("/", orgHandler.ListMembers)
					r.With(middleware.RequireRole(models.RoleOwner)).Post("/", orgHandler.AddMember)
					r.With(middleware.RequireRole(models.RoleOwner)).Put("/{userId}", orgHandler.UpdateMember)
					r.With(middleware.RequireRole(models.RoleAdmin)).Delete("/{userId}", orgHandler.RemoveMember)
					r.With(middleware.RequireRole(models.RoleAdmin)).Put("/{userId}/rate", orgHandler.SetMemberRate)
				})

				// Everyone who has ever logged time here, former members and disabled
				// accounts included — so a report for a collaborator who has left can
				// still resolve their user id. Reporting-oriented, so member-gated.
				r.With(middleware.RequireRole(models.RoleMember)).Get("/contributors", orgHandler.ListContributors)

				r.Route("/clients", func(r chi.Router) {
					r.Get("/", clientHandler.List)
					r.With(middleware.RequireRole(models.RoleAdmin)).Post("/", clientHandler.Create)
					r.With(middleware.RequireRole(models.RoleAdmin)).Put("/{clientId}", clientHandler.Update)
					r.With(middleware.RequireRole(models.RoleAdmin)).Delete("/{clientId}", clientHandler.Delete)
					r.With(middleware.RequireRole(models.RoleOwner)).Put("/{clientId}/transfer", clientHandler.Transfer)

					// Read-only working-days preview for the client's resolved
					// country (client's own, else the org's): the working days,
					// and the weekends/holidays a fill would skip.
					r.With(middleware.RequireRole(models.RoleMember)).Get("/{clientId}/working-days", workingDayHandler.WorkingDays)

					r.Route("/{clientId}/projects", func(r chi.Router) {
						r.Get("/", projectHandler.List)
						r.With(middleware.RequireRole(models.RoleAdmin)).Post("/", projectHandler.Create)
					})
				})

				r.Route("/projects", func(r chi.Router) {
					r.Get("/", projectHandler.List)
					r.With(middleware.RequireRole(models.RoleAdmin)).Put("/{projectId}", projectHandler.Update)
					r.With(middleware.RequireRole(models.RoleAdmin)).Delete("/{projectId}", projectHandler.Delete)
					// A task type (label template) is created under its project.
					r.With(middleware.RequireRole(models.RoleAdmin)).Post("/{projectId}/tasks", taskHandler.Create)
				})

				// Task types ("tasks" in the UI): everyone who logs time reads them
				// to pre-fill a record's label; only admins/owners manage them,
				// matching projects.
				r.Route("/tasks", func(r chi.Router) {
					r.Get("/", taskHandler.List)
					r.With(middleware.RequireRole(models.RoleAdmin)).Put("/{taskId}", taskHandler.Update)
					r.With(middleware.RequireRole(models.RoleAdmin)).Delete("/{taskId}", taskHandler.Delete)
				})

				r.Route("/time-entries", func(r chi.Router) {
					r.Get("/", timeEntryHandler.List)
					r.Get("/range", timeEntryHandler.ListRange)
					r.With(middleware.RequireRole(models.RoleMember)).Post("/", timeEntryHandler.Create)
					// Fill a date range's working days with all-day entries
					// (skips weekends, the resolved country's holidays, and
					// days already logged on the project).
					r.With(middleware.RequireRole(models.RoleMember)).Post("/fill", workingDayHandler.Fill)
					r.With(middleware.RequireRole(models.RoleMember)).Put("/{id}", timeEntryHandler.Update)
					r.With(middleware.RequireRole(models.RoleMember)).Delete("/{id}", timeEntryHandler.Delete)
				})

				r.Route("/reports", func(r chi.Router) {
					r.Use(middleware.RequireRole(models.RoleMember))
					r.Post("/detailed", reportHandler.Detailed)
					r.Post("/summary", reportHandler.Summary)
				})

				r.Route("/import", func(r chi.Router) {
					r.With(middleware.RequireRole(models.RoleAdmin)).Post("/csv", importHandler.ImportCSV)
				})

				// Invoices are owner/admin-only end to end: generating one
				// exposes billing amounts the same way the report PDF/CSV
				// exports already do for that role pair.
				r.Route("/invoices", func(r chi.Router) {
					r.Use(middleware.RequireRole(models.RoleAdmin))
					r.Get("/", invoiceHandler.List)
					r.Post("/preview", invoiceHandler.Preview)
					r.Post("/", invoiceHandler.Generate)
					r.Get("/{invoiceId}/pdf", invoiceHandler.DownloadPDF)
					r.Post("/{invoiceId}/reupload", invoiceHandler.Reupload)
					r.Post("/{invoiceId}/send", invoiceHandler.SendEmail)
					r.Put("/{invoiceId}", invoiceHandler.UpdateStatus)
					r.Delete("/{invoiceId}", invoiceHandler.Delete)
				})

				// Additional costs: flat one-off amounts billed to a client for
				// a day, turned into extra invoice lines at generation. Owner/
				// admin-only, like invoices, since managing them sets what a
				// client is billed.
				r.Route("/additional-costs", func(r chi.Router) {
					r.Use(middleware.RequireRole(models.RoleAdmin))
					r.Get("/", additionalCostHandler.List)
					r.Post("/", additionalCostHandler.Create)
					r.Put("/{costId}", additionalCostHandler.Update)
					r.Delete("/{costId}", additionalCostHandler.Delete)
				})

				// Export jobs are owner/admin-only for managing schedules
				r.Route("/export-jobs", func(r chi.Router) {
					r.Use(middleware.RequireRole(models.RoleAdmin))
					r.Get("/", exportJobHandler.List)
					r.Post("/", exportJobHandler.Create)
					r.Put("/{jobId}", exportJobHandler.Update)
					r.Delete("/{jobId}", exportJobHandler.Delete)
					r.Post("/{jobId}/run", exportJobHandler.RunNow)
				})
			})
		})
	})

	if metricsHandler != nil {
		r.Get("/metrics", metricsHandler.ServeHTTP)
	}

	// Generated after every /v1 route above is registered, so it's always in
	// sync with the router — never a hand-maintained spec file to go stale.
	spec := openapi.Generate(r, "CWClock API", apiVersion, handlers.EndpointDocs())
	r.Get("/openapi.json", handlers.NewOpenAPIHandler(spec))
	r.Get("/", handlers.ServeSwaggerUI)

	return r
}
