package create

import (
	"cwclock/handlers"
	"cwclock/utils"
	"fmt"

	"github.com/spf13/cobra"
)

var (
	orgID    string
	clientID string
	label    string
	amount   float64
	day      string
	format   string
)

var CreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create an additional cost for a client",
	Long:  `This command creates an additional cost - a flat amount (HT) billed to a client for a given day. It is added as an extra line when an invoice is generated for that client over a period covering the day.`,
	Run: func(cmd *cobra.Command, args []string) {
		err := handlers.HandleAdditionalCostCreate(orgID, clientID, label, amount, day, format)
		utils.ExitIfError(err)
	},
}

func init() {
	CreateCmd.DisableFlagsInUseLine = true
	CreateCmd.Flags().StringVarP(&clientID, "client", "c", utils.EMPTY, "Client ID or name the cost is billed to (required)")
	CreateCmd.Flags().StringVarP(&label, "label", "l", utils.EMPTY, "Label of the cost, shown on the invoice as 'Additional cost - <label>' (required)")
	CreateCmd.Flags().Float64VarP(&amount, "amount", "a", 0, "Untaxed amount (HT) of the cost")
	CreateCmd.Flags().StringVarP(&day, "day", "d", utils.EMPTY, "Day the cost is recorded for: YYYY-MM-DD, or a now()/now()-1d style expression (required)")
	CreateCmd.Flags().StringVarP(&orgID, "org", "o", utils.EMPTY, "Organization ID or name (overrides configured org_id)")
	CreateCmd.Flags().StringVarP(&format, "format", "f", utils.EMPTY, "Output format override: pretty|json")

	CreateCmd.Example = fmt.Sprintf(
		"%s\n%s",
		"cwclock additional-cost create -c ACME -l 'Travel expenses' -a 150 -d 2026-05-12",
		"cwclock additional-cost create -c <client-id> -l 'Software licence' -a 99.90 -d now()",
	)
}
