package orca

import (
	"context"
	"errors"
)

// Effort is one reasoning-effort level a model accepts.
type Effort struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ModelInfo is one model of an agent's catalog (`agentSession.modelCatalog`,
// the same listing `orca agent models --agent <id> --json` prints).
type ModelInfo struct {
	ID            string   `json:"id"`
	Label         string   `json:"label"`
	Description   string   `json:"description"`
	IsDefault     bool     `json:"isDefault"`
	Efforts       []Effort `json:"efforts"`
	DefaultEffort string   `json:"defaultEffort"`
}

// BotLaunch is a bot's launch setting (bots.list `launch`): the model and
// options new turns of the chats that use the bot's defaults start with.
// An empty model means the agent's default.
type BotLaunch struct {
	Model   string `json:"model"`
	Options struct {
		Effort string `json:"effort"`
	} `json:"options"`
}

// ChatAgentID is the agent the bot's chats run: chatAgent when set, else
// the bot's agent.
func (b Bot) ChatAgentID() string {
	if b.ChatAgent != "" {
		return b.ChatAgent
	}
	return b.Agent
}

// getAgentModels reads the agent's model catalog. waitForListing asks the
// host to finish listing (as the CLI does); a listing still in progress
// is asked again a few times.
func getAgentModels(ctx context.Context, c caller, agent string) ([]ModelInfo, error) {
	var res struct {
		Models            []ModelInfo `json:"models"`
		ListingInProgress bool        `json:"listingInProgress"`
		WaitExpired       bool        `json:"waitExpired"`
	}
	for attempt := 0; ; attempt++ {
		res.Models, res.ListingInProgress, res.WaitExpired = nil, false, false
		if err := c.call(ctx, "agentSession.modelCatalog", map[string]any{"agent": agent, "waitForListing": true}, &res); err != nil {
			return nil, err
		}
		if !res.ListingInProgress || res.WaitExpired || attempt >= 4 || ctx.Err() != nil {
			break
		}
	}
	if len(res.Models) == 0 {
		if res.ListingInProgress || res.WaitExpired {
			return nil, errors.New(agent + ": the model listing is still in progress, try again")
		}
		return nil, errors.New(agent + ": no model listing for this agent")
	}
	return res.Models, nil
}

func (r *SocketReader) AgentModels(ctx context.Context, agent string) ([]ModelInfo, error) {
	return getAgentModels(ctx, r, agent)
}
func (r *CLIReader) AgentModels(ctx context.Context, agent string) ([]ModelInfo, error) {
	return getAgentModels(ctx, r, agent)
}
func (f *FallbackReader) AgentModels(ctx context.Context, agent string) ([]ModelInfo, error) {
	return fallback(f, func() ([]ModelInfo, error) { return f.Primary.AgentModels(ctx, agent) },
		func() ([]ModelInfo, error) { return f.Secondary.AgentModels(ctx, agent) })
}

// BotSet changes the bot's model (and effort, when given) with
// `orca bot set --bot <name> --model <id> [--effort <level>] --json`, which
// updates the bot's launch setting through bots.update. It applies to the
// whole bot: chats using its defaults switch on their next turn. An empty
// effort leaves the flag out, so the bot keeps its current effort.
func (w *CLIWriter) BotSet(ctx context.Context, bot, model, effort string) (Bot, error) {
	if bot == "" || model == "" {
		return Bot{}, errors.New("bot set: a bot and a model are required")
	}
	args := []string{"bot", "set", "--bot", bot, "--model", model}
	if effort != "" {
		args = append(args, "--effort", effort)
	}
	b, err := w.Runner.Run(ctx, append(args, "--json")...)
	if err != nil {
		return Bot{}, err
	}
	raw, err := parseEnvelope("bot set", b)
	if err != nil {
		return Bot{}, err
	}
	var res struct {
		Bot Bot `json:"bot"`
	}
	if err := decodeResult("bot set", raw, &res); err != nil {
		return Bot{}, err
	}
	return res.Bot, nil
}
