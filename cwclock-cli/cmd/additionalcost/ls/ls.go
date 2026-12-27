package ls

import (
	"cwclock/handlers"
	"cwclock/utils"

	"github.com/spf13/cobra"
)

var (
	format string
	orgID  string
)

var LsCmd = &cobra.Command{
	Use:   "ls",
	Short: "List the organization's additional costs",
	Long:  `This command lists the additional costs of the organization, most recent day first.`,
	Run: func(cmd *cobra.Command, args []string) {
		err := handlers.HandleAdditionalCostList(orgID, format)
		utils.ExitIfError(err)
	},
}

func init() {
	LsCmd.DisableFlagsInUseLine = true
	LsCmd.Flags().StringVarP(&format, "format", "f", utils.EMPTY, "Output format override: pretty|json")
	LsCmd.Flags().StringVarP(&orgID, "org", "o", utils.EMPTY, "Organization ID or name (overrides configured org_id)")
}
