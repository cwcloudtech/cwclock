package handlers

import (
	"cwclock/client"
	"cwclock/config"
	"cwclock/utils"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/olekukonko/tablewriter"
)

// HandleAdditionalCostList lists an organization's additional costs.
func HandleAdditionalCostList(orgOverride string, formatOverride string) error {
	orgID, err := resolveOrgID(orgOverride)
	if err != nil {
		return err
	}

	cli, err := client.NewClient()
	if err != nil {
		return err
	}

	costs, err := cli.ListAdditionalCosts(orgID)
	if err != nil {
		return err
	}

	if config.GetDefaultFormat(formatOverride) == "json" {
		utils.PrintJson(costs)
		return nil
	}

	displayAdditionalCostsAsTable(orgID, costs)
	return nil
}

func HandleAdditionalCostCreate(orgOverride string, clientOverride string, label string, amount float64, dayExpr string, formatOverride string) error {
	if utils.IsBlank(strings.TrimSpace(label)) {
		return fmt.Errorf("a label is required: use -l or --label")
	}
	if utils.IsBlank(strings.TrimSpace(clientOverride)) {
		return fmt.Errorf("a client is required: use -c or --client")
	}

	day, err := resolveCostDay(dayExpr)
	if err != nil {
		return err
	}

	orgID, err := resolveOrgID(orgOverride)
	if err != nil {
		return err
	}

	clientID, err := resolveClientID(orgID, clientOverride)
	if err != nil {
		return err
	}

	cli, err := client.NewClient()
	if err != nil {
		return err
	}

	cost, err := cli.CreateAdditionalCost(orgID, client.AdditionalCostPayload{
		ClientID: clientID,
		Label:    strings.TrimSpace(label),
		AmountHT: amount,
		Day:      day,
	})
	if err != nil {
		return err
	}

	renderAdditionalCost(orgID, cost, formatOverride)
	return nil
}

func HandleAdditionalCostUpdate(orgOverride string, id string, clientOverride string, label string, amount float64, dayExpr string, formatOverride string) error {
	trimmedID := strings.TrimSpace(id)
	if utils.IsBlank(trimmedID) {
		return fmt.Errorf("additional cost id is required: use -i or --id")
	}
	if utils.IsBlank(strings.TrimSpace(label)) {
		return fmt.Errorf("a label is required: use -l or --label")
	}

	day, err := resolveCostDay(dayExpr)
	if err != nil {
		return err
	}

	orgID, err := resolveOrgID(orgOverride)
	if err != nil {
		return err
	}

	payload := client.AdditionalCostPayload{
		Label:    strings.TrimSpace(label),
		AmountHT: amount,
		Day:      day,
	}

	// Optional reassignment to another client of the same organization.
	if utils.IsNotBlank(strings.TrimSpace(clientOverride)) {
		clientID, err := resolveClientID(orgID, clientOverride)
		if err != nil {
			return err
		}
		payload.ClientID = clientID
	}

	cli, err := client.NewClient()
	if err != nil {
		return err
	}

	cost, err := cli.UpdateAdditionalCost(orgID, trimmedID, payload)
	if err != nil {
		return err
	}

	renderAdditionalCost(orgID, cost, formatOverride)
	return nil
}

func HandleAdditionalCostDelete(orgOverride string, id string) error {
	trimmedID := strings.TrimSpace(id)
	if utils.IsBlank(trimmedID) {
		return fmt.Errorf("additional cost id is required: use -i or --id")
	}

	orgID, err := resolveOrgID(orgOverride)
	if err != nil {
		return err
	}

	cli, err := client.NewClient()
	if err != nil {
		return err
	}

	if err := cli.DeleteAdditionalCost(orgID, trimmedID); err != nil {
		return err
	}

	fmt.Printf("id = %v\n", trimmedID)
	return nil
}

// resolveCostDay turns the --day expression (a bare YYYY-MM-DD, or a now()
// style expression like the record command) into the YYYY-MM-DD the API wants.
func resolveCostDay(dayExpr string) (string, error) {
	if utils.IsBlank(strings.TrimSpace(dayExpr)) {
		return utils.EMPTY, fmt.Errorf("a day is required: use -d or --day (YYYY-MM-DD)")
	}
	day, err := utils.ParseTimeExpr(dayExpr)
	if err != nil {
		return utils.EMPTY, fmt.Errorf("invalid day: %w", err)
	}
	return day.Format(dayLayout), nil
}

func renderAdditionalCost(orgID string, cost client.AdditionalCost, formatOverride string) {
	if config.GetDefaultFormat(formatOverride) == "json" {
		utils.PrintJson(cost)
		return
	}
	displayAdditionalCostsAsTable(orgID, []client.AdditionalCost{cost})
}

func displayAdditionalCostsAsTable(orgID string, costs []client.AdditionalCost) {
	names := clientNamesByID(orgID)

	table := tablewriter.NewWriter(os.Stdout)
	table.SetHeader([]string{"ID", "Day", "Client", "Label", "Amount HT"})
	table.SetAutoWrapText(false)
	table.SetColWidth(60)

	if utils.IsEmpty(costs) {
		table.Append([]string{"No additional costs available", utils.EMPTY, utils.EMPTY, utils.EMPTY, utils.EMPTY})
		table.Render()
		return
	}

	for _, c := range costs {
		clientLabel := names[c.ClientID]
		if utils.IsBlank(clientLabel) {
			clientLabel = c.ClientID
		}
		table.Append([]string{
			c.ID,
			c.Day,
			clientLabel,
			c.Label,
			strconv.FormatFloat(c.AmountHT, 'f', 2, 64),
		})
	}
	table.Render()
}

// clientNamesByID builds a client id -> name map for display, best-effort: a
// lookup failure just leaves the table showing raw ids.
func clientNamesByID(orgID string) map[string]string {
	names := map[string]string{}
	cli, err := client.NewClient()
	if err != nil {
		return names
	}
	clients, err := cli.ListOrgClients(orgID)
	if err != nil {
		return names
	}
	for _, c := range clients {
		names[c.ID] = c.Name
	}
	return names
}
