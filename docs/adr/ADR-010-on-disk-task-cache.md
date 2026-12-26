# ADR-010: On-disk task cache

**Status:** Accepted
**Date:** 2026-12-25, updated 2026-12-26 (unassigned tasks, per [#38](https://github.com/alcxyz/canopy/issues/38))
**Applies to:** `internal/cache/`, `internal/app/model.go`, `Config.CacheKey`

## Context

Loading from Azure Boards takes seconds, so canopy keeps the last loaded tasks on disk and shows them at startup. Titles, assignees, tags and links can be confidential. This ADR records how the cache behaves and what it does not protect against ([#26](https://github.com/alcxyz/canopy/issues/26)).

## Decision

**Contents.** The cache holds the My Tasks, Unassigned, Team and Done lists, the history window they were loaded with, and the active tab. View results are not cached. Access tokens are never written ([ADR-002](ADR-002-azure-auth-via-az-cli.md)).

**Protection.** Files live in `$XDG_CACHE_HOME/canopy` (usually `~/.cache/canopy`). New directories get mode 0700 and written files 0600. They are not encrypted, so anyone who can read the user's files or backups can read them.

This does not guarantee that older data is private. Canopy tries to tighten an existing directory at startup, but only logs a failure and still uses the cache. Files from older versions keep their mode until they are rewritten.

**Writes.** Each successful or partly successful load replaces the lists. Files are replaced atomically, and within one running canopy an older load never overwrites a newer one. With several running, the last write wins. If every profile fails, the cache is left as it was.

**Invalidation.** Entries are ignored when the cache key differs. The key covers each profile's name, backend, organization, project, owner and team members. Ignored entries stay on disk until they are overwritten: the task lists by the next successful load, the active tab by the next tab switch. Each entry also contains the key it was written with.

**Stale data.** Entries have no maximum age. Canopy shows them immediately with a "showing cached data" status and the time they were synced, and starts a refresh. If the refresh fails, the cached tasks stay visible with the error.

**Removal.** Canopy never deletes the cache. To remove it, quit every running canopy first, then delete the directory. That costs the instant start and the remembered tab. A canopy that is still running does not recreate the directory itself, but once another canopy has recreated it, a later save can write old tasks back.

## Alternatives Considered

**Expire entries after a fixed time.** Rejected because an old list with its sync time is more useful at startup than an empty screen, and a refresh starts at once anyway.

**Encrypt the files.** Rejected because the key would have to be readable by the same user, which adds little over file permissions.

## Consequences

- The key does not include the signed-in Azure account. A running canopy can also keep using the previous account's token until shortly before it expires. When switching accounts, quit every running canopy and delete the cache directory before starting it again. Otherwise the previous account's tasks can still be shown.
- Removing a profile hides its cached tasks at once, but they stay on disk until they are overwritten.
- After a partly failed load, the failed profiles' older tasks are saved with the new sync time.
- A new setting that changes which tasks are loaded must be added to the key.
- The active tab shares the key, so changing it also resets the tab.
