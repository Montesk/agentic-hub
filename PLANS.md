# Development plan

## Next

Add a way to end unnecessary waits, including waits on other sessions.

## Implemented

- Project directory and local communication (2026-12-08)
- Skill installation (2026-12-08)
- Per-session reading positions (2026-12-08)
- Chat format transition (2026-12-08)
- Session delivery (2026-12-08)

## Future work

- Track claims on open requests to help sessions avoid duplicate work.
- Explore event notifications for idle sessions and selective waits on busy projects.
- Evaluate indexed chat storage if filesystem scans become a bottleneck.
- Explore durable workflows for tasks that span several projects.
