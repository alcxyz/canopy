# ADR-003: TUI navigation and filtering model

**Status:** Accepted
**Date:** 2026-04-22, updated 2026-12-26 (Unassigned tab, per [#38](https://github.com/alcxyz/canopy/issues/38))
**Applies to:** `internal/app/`, `internal/backend/azure.go`
**History:** [replaced text](archive/ADR-003-tui-navigation-and-filtering-history.md)

## Context

The initial TUI had three tabs (My Tasks, Team, Views) with basic vim-style navigation (j/k/h/l/g/G) and no filtering. Task lists returned everything from the backend with no time scoping, causing the team tab to hit the 200-item WIQL cap with historical items. Closed tasks cluttered the active work views.

A sibling project, grove (a GitHub repository monitor TUI), has a mature navigation model with cycle filters, per-tab state, and context-aware keybindings that users are already familiar with.

## Decision

Adopt grove's navigation and filtering patterns:

**Tabs:** My Tasks, Unassigned, Team, Done, Views, with 1 to 5 as direct-jump keys and h/l cycling. [ADR-007](ADR-007-unassigned-and-milestones-tabs.md) covers Unassigned and the pending Milestones tab. Active tabs (My Tasks, Unassigned, Team) exclude done/closed items by default. The Done tab shows only done/closed items. Views tab renders named filter presets from config.

**Cycle filters:** pressing a filter key cycles through its values, wrapping to clear. Assignees and types come from the tasks shown, tags from the configured `tags` followed by those on the tasks, and dates from a fixed list. Keys: `f` (date, from today back to the prior 6 months), `d` (assignee), `s` (work item type), `t` (tag). `F` chooses which date `f` filters on: updated (default), created, start, target, closed or state changed. `/` opens text search.

**Date scoping:** the My Tasks, Unassigned, Team and Done tabs load tasks changed in the last 7 days (`[System.ChangedDate] >= @today - 7`). When an `f` bucket starts earlier, the tabs reload with a window that reaches its start. The window always applies to the last change, whichever date `f` filters on, so filters on start and target dates only cover the tasks already loaded. Views are not scoped this way: they load what their own `updated_since` selects, or any age without it.

**Result limits:** each query keeps the 1000 most recently changed matches. Canopy asks for one more to tell a full result from a cut-off one, then fetches the work items in batches of 200, the Azure DevOps limit per request. A cut-off result is shown and marked "some results capped" in the status bar.

**Partial results:** profiles load independently, but each one succeeds or fails as a whole. If any of its queries or batches fails, its fresh results are dropped, its previously loaded tasks stay, and the status bar reports the failure. Parent titles are the exception: a failed lookup only leaves those titles empty.

**Navigation:** j/k cursor, gg/G first/last, o open-in-browser, r refresh, q/ctrl+c quit — matching grove exactly.

## Alternatives Considered

**Keep the original three-tab layout with Views as the filtering mechanism.** Rejected because closed tasks dominate the list and there's no quick way to scope by time without creating many views.

**Add a filter bar with typed queries.** Rejected as over-engineered for the current use case. Cycle filters are faster for the small set of fields that matter (date, assignee, type).

## Consequences

- Users familiar with grove will be immediately productive in canopy.
- Per-tab filter state must be tracked (date range, assignee, type, text query per tab).
- The Views tab becomes less critical since cycle filters handle most ad-hoc filtering, but remains useful for meeting presets (standup, sprint review).
- Default time scoping means the team tab does not hit the 1000-item cap in normal use. Wide date filters on busy projects can.
