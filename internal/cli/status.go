package cli

import (
	"flag"
	"fmt"

	"bond-tool/internal/inspect"
)

type bondJSON struct {
	Name               string   `json:"name"`
	Mode               string   `json:"mode"`
	ModeRaw            string   `json:"mode_raw"`
	MIIStatus          string   `json:"mii_status"`
	MIIPollingInterval int      `json:"mii_polling_interval_ms"`
	UpDelay            int      `json:"up_delay_ms"`
	DownDelay          int      `json:"down_delay_ms"`
	LACPRate           string   `json:"lacp_rate,omitempty"`
	TransmitHashPolicy string   `json:"transmit_hash_policy,omitempty"`
	HealthySlaves      int      `json:"healthy_slaves"`
	Slaves             []string `json:"slaves"`
}

func runStatus(c Context, args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(c.Stderr)
	jsonOut := fs.Bool("json", false, "以 JSON 输出")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}

	bonds, err := inspect.ListBonds(c.Paths)
	if err != nil {
		fmt.Fprintf(c.Stderr, "%v\n", err)
		return ExitRuntime
	}

	if *jsonOut {
		out := make([]bondJSON, 0, len(bonds))
		for _, b := range bonds {
			item := bondJSON{
				Name:               b.Name,
				Mode:               b.ModeName,
				ModeRaw:            b.Mode,
				MIIStatus:          b.MIIStatus,
				MIIPollingInterval: b.MIIPollingInterval,
				UpDelay:            b.UpDelay,
				DownDelay:          b.DownDelay,
				LACPRate:           b.LACPRate,
				TransmitHashPolicy: b.TransmitHashPolicy,
				HealthySlaves:      b.HealthySlaves(),
			}
			for _, s := range b.Slaves {
				item.Slaves = append(item.Slaves, s.Interface)
			}
			out = append(out, item)
		}
		return printJSON(c.Stdout, out)
	}

	printBonds(c.Stdout, bonds)
	return ExitOK
}
