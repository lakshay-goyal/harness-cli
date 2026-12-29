package shareddtos

// PrintSessionDTO is the one JSON object `forge -p --json` prints on stdout. Scripts read these names.
type PrintSessionDTO struct {
	Status     string          `json:"status"`      // "done", "needs_person" (exit code 7) or "failed"
	ExitCode   int             `json:"exit_code"`   // the exit code of the process
	Answer     string          `json:"answer"`      // the agent's text after its last tool call
	Question   string          `json:"question"`    // the first question nobody answered; "" when there is none
	Phases     []PrintPhaseDTO `json:"phases"`      // every phase in pipeline order; [] when the folder has no project
	Cost       PrintCostDTO    `json:"cost"`        // known costs, and the tokens without a known price
	ReportPath string          `json:"report_path"` // the last report this run saved, from the project folder; "" for none
}

// PrintPhaseDTO is where one phase of the project stands after the run.
type PrintPhaseDTO struct {
	Phase         string `json:"phase"`
	Status        string `json:"status"`
	BlockedReason string `json:"blocked_reason"`
}

// PrintCostDTO is the cost of the chat model in this run, and everything saved for the project so far. The two are not
// meant to be added. Chat calls made before the project exists are only in Chat.
type PrintCostDTO struct {
	Chat    PrintCostPartDTO `json:"chat"`
	Project PrintCostPartDTO `json:"project"`
}

// PrintCostPartDTO is one sum of costs.
type PrintCostPartDTO struct {
	KnownUSD          float64 `json:"known_usd"`
	UnknownCostTokens int     `json:"unknown_cost_tokens"` // tokens without a known price; not in known_usd
	HasUnknownCost    bool    `json:"has_unknown_cost"`    // some call has an unknown cost, even with 0 counted tokens
	IsEstimate        bool    `json:"is_estimate"`         // some part of known_usd comes from a price list
}
