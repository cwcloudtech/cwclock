package scheduler

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/robfig/cron/v3"

	"cwclock-api/internal/models"
	"cwclock-api/internal/notify"
	"cwclock-api/internal/store"
)

// ExportFileKindReport and ExportFileKindInvoice tag an ExportReportFile as
// either a freshly generated report or an attached, already-existing
// invoice (see ExportReportGenerator) - ExportDeliveryService's email
// delivery uses the mix present in one run to word its body appropriately
// (ai-instruct-81).
const (
	ExportFileKindReport  = "report"
	ExportFileKindInvoice = "invoice"
)

// ExportReportFile is one generated report attachment ready for delivery to
// an export job's targets.
type ExportReportFile struct {
	Filename string
	MimeType string
	Data     []byte
	Kind     string // ExportFileKindReport or ExportFileKindInvoice
}

// ExportReportGenerator produces the attachment(s) for one of an export
// job's reportType values ("summary-pdf", "summary-csv", "detailed-pdf",
// "detailed-csv", "unpaid-invoices", "all-invoices"). startDate/endDate are
// already-resolved "YYYY-MM-DD" bounds (see ParseTimePeriod) - resolved
// once per run so every report and the delivery email agree on the exact
// same range. Most report types produce exactly one file, but
// "unpaid-invoices"/"all-invoices" don't generate anything new - they
// attach every already-existing invoice (unpaid-only, or every status)
// whose selected period falls in range for the job's selected clients
// (projectIDs is ignored for them, invoices aren't scoped by project),
// which can be zero, one, or many files.
type ExportReportGenerator interface {
	GenerateReport(ctx context.Context, reportType string, orgID string, clientIDs, projectIDs []string, startDate, endDate string, includeFinancial bool) ([]ExportReportFile, error)
}

// ExportDeliveryService delivers a set of already-generated reports to one
// export target - by email, or by pushing them to the target's own
// S3/Google Drive/git connection (see models.ExportTarget.Connection).
// startTime/endTime are the run's resolved period, for the delivery
// email's subject/body (in full ISO precision, since a period can be as
// short as an hour - a bare date would be misleading).
type ExportDeliveryService interface {
	Deliver(ctx context.Context, orgID, jobName string, startTime, endTime time.Time, target models.ExportTarget, reports []ExportReportFile) error
}

// ExportJobScheduler runs every organization's enabled export jobs on their
// configured cron expression, generating the requested reports and
// delivering them to each of the job's targets.
type ExportJobScheduler struct {
	cron     *cron.Cron
	jobs     *store.ExportJobStore
	reports  ExportReportGenerator
	delivery ExportDeliveryService
	entryIDs map[string]cron.EntryID // Maps export job ID to cron entry ID
	disc     *notify.Notifier         // [SCHEDULE] start/finish alerts (optional)
}

func NewExportJobScheduler(
	jobs *store.ExportJobStore,
	reportGenerator ExportReportGenerator,
	delivery ExportDeliveryService,
) *ExportJobScheduler {
	return &ExportJobScheduler{
		cron:     cron.New(),
		jobs:     jobs,
		reports:  reportGenerator,
		delivery: delivery,
		entryIDs: make(map[string]cron.EntryID),
	}
}

// WithNotifier wires the Discord transport so each cron run posts a [SCHEDULE]
// start/finish notice. Optional and best-effort.
func (s *ExportJobScheduler) WithNotifier(disc *notify.Notifier) *ExportJobScheduler {
	s.disc = disc
	return s
}

// announce posts a Discord notice off the run's path (best-effort/async, nil-safe).
func (s *ExportJobScheduler) announce(text string) {
	go func() { _ = s.disc.SendText(context.Background(), text) }()
}

// Start starts the cron runner and schedules every currently-enabled export
// job across all organizations, so jobs created in a previous run of the
// API resume firing after a restart.
func (s *ExportJobScheduler) Start(ctx context.Context) error {
	s.cron.Start()

	jobs, err := s.jobs.ListAllEnabled(ctx)
	if err != nil {
		return fmt.Errorf("failed to load enabled export jobs: %w", err)
	}
	for _, job := range jobs {
		if err := s.ScheduleJob(job); err != nil {
			log.Printf("export job %s: failed to schedule at startup: %v", job.ID, err)
		}
	}
	return nil
}

// ValidCronExpression reports whether expr parses as a standard 5-field
// cron expression, the same parser ScheduleJob's cron.AddFunc uses - so an
// invalid expression is rejected by the API at creation time rather than
// only failing silently once the scheduler tries to run it.
func ValidCronExpression(expr string) bool {
	_, err := cron.ParseStandard(expr)
	return err == nil
}

// NextRunAt computes the next time expr will fire after now, purely from
// the cron expression itself - it doesn't consult a running scheduler's
// entries, so it works the same whether or not this process is the one
// actually running the job (e.g. right after a create/update, before
// ScheduleJob's own entry would reflect it). Returns nil for an expression
// that fails to parse, which shouldn't happen for anything that already
// passed ValidCronExpression.
func NextRunAt(cronExpression string) *time.Time {
	schedule, err := cron.ParseStandard(cronExpression)
	if err != nil {
		return nil
	}
	next := schedule.Next(time.Now())
	return &next
}

func (s *ExportJobScheduler) Stop() {
	<-s.cron.Stop().Done()
}

// RunNow executes job immediately, outside its normal cron schedule - for
// the "run now" button, so an admin can verify a job's reports/targets are
// configured correctly without waiting for its next scheduled fire. Runs
// the exact same executeJob path a real cron trigger uses (so delivery and
// error logging behave identically either way), synchronously in the
// caller's own goroutine/context, unlike a scheduled run which always fires
// on the cron runner's own goroutine with context.Background().
func (s *ExportJobScheduler) RunNow(ctx context.Context, job models.ExportJob) {
	s.executeJob(ctx, job)
}

// ScheduleJob (re)schedules job on its cron expression, replacing any
// entry already scheduled for the same job ID - so it's safe to call again
// after an update. A disabled job is only unscheduled (a no-op if it wasn't
// scheduled to begin with).
func (s *ExportJobScheduler) ScheduleJob(job models.ExportJob) error {
	if entryID, exists := s.entryIDs[job.ID]; exists {
		s.cron.Remove(entryID)
		delete(s.entryIDs, job.ID)
	}

	if !job.Enabled {
		return nil
	}

	// context.Background() rather than a caller-supplied context: this
	// closure fires later, on the cron runner's own goroutine, well after
	// whichever request (or startup call) scheduled it has returned - a
	// request-scoped context would already be canceled by then.
	entryID, err := s.cron.AddFunc(job.CronExpression, func() {
		s.executeJob(context.Background(), job)
	})
	if err != nil {
		return fmt.Errorf("failed to schedule job %s: %w", job.ID, err)
	}

	s.entryIDs[job.ID] = entryID
	return nil
}

func (s *ExportJobScheduler) UnscheduleJob(jobID string) {
	if entryID, exists := s.entryIDs[jobID]; exists {
		s.cron.Remove(entryID)
		delete(s.entryIDs, jobID)
	}
}

func (s *ExportJobScheduler) executeJob(ctx context.Context, job models.ExportJob) {
	log.Printf("export job %s: starting", job.ID)
	s.announce(fmt.Sprintf("[SCHEDULE] :clock: job = %s (%s) starting", job.Name, job.ID))

	startTime, endTime, err := ParseTimePeriod(job.TimePeriod)
	if err != nil {
		log.Printf("export job %s: invalid time period %q: %v", job.ID, job.TimePeriod, err)
		return
	}
	// The report filter only understands day granularity (see
	// store.ReportFilter/reportWhereClause) - the email delivered alongside
	// it keeps the full startTime/endTime precision (see
	// ExportDeliveryService), since a sub-day period would otherwise show
	// as the same date twice.
	startDate := startTime.Format("2006-01-02")
	endDate := endTime.Format("2006-01-02")

	reportTypes := effectiveReportTypes(job.ReportTypes)
	reports := make([]ExportReportFile, 0, len(reportTypes))
	for _, reportType := range reportTypes {
		files, err := s.reports.GenerateReport(ctx, reportType, job.OrganizationID, job.ClientIDs, job.ProjectIDs, startDate, endDate, job.IncludeFinancial)
		if err != nil {
			log.Printf("export job %s: failed to generate %s report: %v", job.ID, reportType, err)
			continue
		}
		reports = append(reports, files...)
	}
	if len(reports) == 0 {
		log.Printf("export job %s: no reports generated, skipping delivery", job.ID)
		return
	}

	for _, target := range job.Targets {
		if err := s.delivery.Deliver(ctx, job.OrganizationID, job.Name, startTime, endTime, target, reports); err != nil {
			log.Printf("export job %s: failed to deliver to %s target: %v", job.ID, target.Type, err)
		}
	}

	log.Printf("export job %s: completed", job.ID)
	s.announce(fmt.Sprintf("[SCHEDULE] :clock: job = %s (%s) ending", job.Name, job.ID))
}

// effectiveReportTypes drops "unpaid-invoices" when "all-invoices" is also
// selected: "all-invoices" already includes every unpaid one, so running
// both would attach every unpaid invoice twice (ai-instruct-81).
func effectiveReportTypes(reportTypes []string) []string {
	hasAll := slices.Contains(reportTypes, "all-invoices")
	hasUnpaid := slices.Contains(reportTypes, "unpaid-invoices")
	if !hasAll || !hasUnpaid {
		return reportTypes
	}

	filtered := make([]string, 0, len(reportTypes))
	for _, rt := range reportTypes {
		if rt != "unpaid-invoices" {
			filtered = append(filtered, rt)
		}
	}
	return filtered
}

// ParseTimePeriod converts a time period expression like "now()-1d" to
// actual start/end instants.
func ParseTimePeriod(period string) (startTime, endTime time.Time, err error) {
	period = strings.TrimSpace(period)

	endTime = time.Now()

	if strings.HasPrefix(period, "now()-") {
		// Parse expressions like "now()-1d", "now()-1h", "now()-30m", etc.
		suffix := strings.TrimPrefix(period, "now()-")

		if strings.HasSuffix(suffix, "d") {
			daysStr := strings.TrimSuffix(suffix, "d")
			var days int
			if _, err := fmt.Sscanf(daysStr, "%d", &days); err != nil {
				return time.Time{}, time.Time{}, fmt.Errorf("invalid day count: %s", daysStr)
			}
			startTime = endTime.AddDate(0, 0, -days)
		} else if strings.HasSuffix(suffix, "h") {
			hoursStr := strings.TrimSuffix(suffix, "h")
			var hours int
			if _, err := fmt.Sscanf(hoursStr, "%d", &hours); err != nil {
				return time.Time{}, time.Time{}, fmt.Errorf("invalid hour count: %s", hoursStr)
			}
			startTime = endTime.Add(-time.Duration(hours) * time.Hour)
		} else if strings.HasSuffix(suffix, "m") {
			minutesStr := strings.TrimSuffix(suffix, "m")
			var minutes int
			if _, err := fmt.Sscanf(minutesStr, "%d", &minutes); err != nil {
				return time.Time{}, time.Time{}, fmt.Errorf("invalid minute count: %s", minutesStr)
			}
			startTime = endTime.Add(-time.Duration(minutes) * time.Minute)
		} else {
			return time.Time{}, time.Time{}, fmt.Errorf("unsupported time period format: %s", period)
		}
	} else if strings.HasPrefix(period, "now()") {
		startTime = endTime
	} else {
		return time.Time{}, time.Time{}, fmt.Errorf("unsupported time period format: %s", period)
	}

	return startTime, endTime, nil
}
