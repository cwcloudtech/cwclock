package update

import (
	"cwclock/handlers"
	"cwclock/utils"

	"github.com/spf13/cobra"
)

var (
	orgID    string
	id       string
	clientID string
	label    string
	amount   float64
	day      string
	format   string
)

var UpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Update an additional cost",
	Long:  `This command updates an additional cost by its ID. --label, --amount and --day are reapplied; pass --client to move the cost to another client of the same organization.`,
	Run: func(cmd *cobra.Command, args []string) {
		err := handlers.HandleAdditionalCostUpdate(orgID, id, clientID, label, amount, day, format)
		utils.ExitIfError(err)
	},
}

func init() {
	UpdateCmd.DisableFlagsInUseLine = true
	UpdateCmd.Flags().StringVarP(&id, "id", "i", utils.EMPTY, "Additional cost ID to update (required)")
	UpdateCmd.Flags().StringVarP(&clientID, "client", "c", utils.EMPTY, "Client ID or name to reassign the cost to (optional; kept as-is when omitted)")
	UpdateCmd.Flags().StringVarP(&label, "label", "l", utils.EMPTY, "Label of the cost (required)")
	UpdateCmd.Flags().Float64VarP(&amount, "amount", "a", 0, "Untaxed amount (HT) of the cost")
	UpdateCmd.Flags().StringVarP(&day, "day", "d", utils.EMPTY, "Day the cost is recorded for: YYYY-MM-DD, or a now()/now()-1d style expression (required)")
	UpdateCmd.Flags().StringVarP(&orgID, "org", "o", utils.EMPTY, "Organization ID or name (overrides configured org_id)")
	UpdateCmd.Flags().StringVarP(&format, "format", "f", utils.EMPTY, "Output format override: pretty|json")

	UpdateCmd.Example = "cwclock additional-cost update -i <cost-id> -l 'Travel expenses' -a 175 -d 2026-05-12"
}
