package additionalcost

import (
	"cwclock/cmd/additionalcost/create"
	"cwclock/cmd/additionalcost/delete"
	"cwclock/cmd/additionalcost/ls"
	"cwclock/cmd/additionalcost/update"

	"github.com/spf13/cobra"
)

var AdditionalCostCmd = &cobra.Command{
	Use:     "additional-cost",
	Aliases: []string{"additional-costs", "cost", "costs"},
	Short:   "Manage additional costs billed to a client",
	Long:    `This command lets you list, create, update and delete additional costs. An additional cost is a flat one-off amount billed to a client for a given day, added as an extra line ("Additional cost - {label}", quantity 1, amount HT) when an invoice is generated for that client over a period covering its day.`,
	Run: func(cmd *cobra.Command, args []string) {
		cmd.Help()
	},
}

func init() {
	AdditionalCostCmd.DisableFlagsInUseLine = true
	AdditionalCostCmd.AddCommand(ls.LsCmd)
	AdditionalCostCmd.AddCommand(create.CreateCmd)
	AdditionalCostCmd.AddCommand(update.UpdateCmd)
	AdditionalCostCmd.AddCommand(delete.DeleteCmd)
}
