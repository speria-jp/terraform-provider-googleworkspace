---
paths:
  - ".agents/plans/**"
---

# Implementation Planning

`.agents/plans/**` の planning 正本は `.agents/docs/planning-review.md` とする。
この rule は、Codex / Claude が plan file を編集したときに自動で思い出すための短い入口である。

- plan の status は `.agents/docs/planning-review.md` の定型語彙（`Draft` / `Human Review Pending` / `AI Critical Review Pending` / `Ready for Implementation` / `Blocked` / `Implemented`）に寄せる。
- 未決事項は `Open Questions` のまま残さず、`Default Decisions` / `Human Decisions Required` / `Agent-resolvable Decisions` に分類する。
- schema の breaking change、実 Workspace 環境への影響、credential、リリースに関わる判断は `Human Decisions Required` に置き、独断で確定しない。
