package delete

import (
	"cwclock/handlers"
	"cwclock/utils"

	"github.com/spf13/cobra"
)

var (
	id    string
	orgID string
)

var DeleteCmd = &cobra.Command{
	Use:   "delete",
	Short: "Delete an additional cost",
	Long:  `This command lets you delete an additional cost by its ID.`,
	Run: func(cmd *cobra.Command, args []string) {
		err := handlers.HandleAdditionalCostDelete(orgID, id)
		utils.ExitIfError(err)
	},
}

func init() {
	DeleteCmd.DisableFlagsInUseLine = true
	DeleteCmd.Flags().StringVarP(&id, "id", "i", utils.EMPTY, "Additional cost ID to delete")
	DeleteCmd.Flags().StringVarP(&orgID, "org", "o", utils.EMPTY, "Organization ID or name (overrides configured org_id)")
}
