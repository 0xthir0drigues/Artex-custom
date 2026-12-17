# Independent Side Questions (`/btw`)

Regular chat, a task's MainAgent, and that task's own Workers support independent side questions. Enter `/btw question` in the main input to submit one. An empty `/btw`, or the “Side question” button, opens the history. Desktop uses a resizable sidebar; mobile uses a drawer.

Answers use a snapshot of the agent context taken when the question is submitted. The feature supports streaming, follow-up questions, stopping, and clearing. Closing the panel, refreshing the page, or disconnecting SSE does not cancel the model request. Stop affects only the current side question. Clear cancels side questions and deletes their history while retaining the main-context snapshot.

## Implementation boundaries

The implementation uses Go, the embedded norma runtime, Next.js, and the existing Markdown, ResizablePanel, Drawer, and AlertDialog components. It adds no side-question dependencies. Planner, Workers inherited from other tasks, and tool-oriented subtask upgrades are outside this feature's scope.

```mermaid
flowchart LR
    A[Main agent QueryDeps] --> B[Actual provider binding]
    B --> C[Immutable structured snapshot]
    B --> D[Normal main-agent tool loop]
    C --> E[(Latest PostgreSQL snapshot)]
    E --> F[Snapshot + recent successful side questions + question]
    F --> G[Single SideQuestionService provider request]
    G --> H[(Independent side-question history and usage)]
    H --> I[Cumulative-answer SSE / side-question panel]
```

- `capture.go` marks only main-loop requests in `Options.Deps.CallModel` and `CallModelSync`. The provider decorator is inside the concrete model and after outer pool routing, so it records the model that was actually selected. Compaction and summary requests do not replace the snapshot.
- Snapshots are published when a request starts, after a complete model reply, and at the final run state. Partially generated replies are not published. Tool calls remain paired through norma's `MessagesForAPI`; tool results enter the snapshot on the next main-model request or final run state. Stream interruption retains the previous valid boundary.
- JSON deep copies preserve structured messages, system prompts, tool definitions, and generation parameters. Model inference holds neither the snapshot lock nor a database transaction.
- `SideQuestionService` calls the concrete provider. It may first generate a side-question summary. A final answer may compact and retry only once when the first call exceeds context before emitting text or a tool call. It creates no agent session and has no tool executor, main transcript, activity stream, task graph, or task-model failover chain. Tool definitions remain in answer requests only to preserve existing structured tool context; summary requests receive no tools. Newly returned tool calls have no execution path.
- Each parent session may have one running request, with at most four per service process and a 120-second timeout. Side questions use an independent cancellation context tied to the service lifecycle.
- A request stores its model-configuration reference and a non-sensitive identity summary. Credentials are read from the existing configuration when requested. If the configuration is deleted, or identity fields such as model, protocol, or address change, the main agent must run again to refresh the snapshot. Tests do not change the product's default model.

## Persistence and recovery

`db/schema.sql` creates `side_question_sessions` and `side_question_requests`. The former stores the parent resource, latest snapshot, run number, version, and clear version. The latter stores the question, cumulative answer, status, model, snapshot time, usage, event sequence, and pagination ordinal.

Parent-session keys use either a conversation ID or task ID + exploration ID + intent ID. Workers do not use reusable execution-slot names.

Snapshots are merged by parent session and flushed at most once every 250 ms. The database compares `(run_id, version)` to prevent an old version from overwriting a newer one. The selected snapshot is saved again before side-question submission. A successfully stored large snapshot is released from memory; a failed write retains its pending version. Cumulative answer content is stored at most once every 250 ms while streaming, with immediate final-state persistence and bounded retries after database errors.

At startup, the service changes leftover `running` requests to `interrupted`, preserving stored partial answers and usage without automatically replaying requests. The most recently stored context can answer the next question directly. Old sessions without snapshots must first run the main agent; context is not reconstructed from UI activity records.

Clearing increments the clear version and deletes requests. Conditional updates prevent late callbacks from restoring cleared data. Physical deletion of a parent resource uses foreign-key cascading. Logical Worker deletion removes side-question data in the same transaction and rejects later snapshots. Task archival first blocks new requests, waits for the main flow to stop, and cancels and waits for side-question persistence. Archive format v3 includes this data and remains compatible with v1/v2 archives that lack the side-question tables.

Full history is retained and returned in pages of at most 20 items using an ordinal cursor. Model requests replay at most the latest 20 successful question-and-answer pairs and also apply a token budget. Older exchanges are maintained in a separate rolling summary. If the main context exceeds its budget, only older parts of the side-question copy are summarized, preserving recent structured tool calls and results. Summary generation, preparation progress, and usage share the side question's concurrency, cancellation, and 120-second timeout. See [Context Budget and Open-Source References](CONTEXT_BUDGET.md).

## HTTP contract

The following routes use `{parent}` and retain existing authentication and resource validation:

| Request | Response and behavior |
|---|---|
| `GET {parent}/side-questions?before={ordinal}` | Returns `items` newest first, independent `current` running state, `snapshot` metadata, and `next_cursor`; cursor 0 means the newest page or no next page. |
| `POST {parent}/side-questions` | Accepts `{ "question": "…", "client_request_id": "UUID" }`; a new request returns 202, while the same ID and question return the existing object with 200. |
| `DELETE {parent}/side-questions` | Cancels and clears side questions for the current parent session. |
| `GET /api/side-questions/{requestID}/events` | Sends `snapshot` SSE events whose increasing `id` and `data` contain the complete cumulative request object; clearing sends `cleared`. |
| `POST /api/side-questions/{requestID}/cancel` | Explicitly cancels the request; its final state remains available through history or SSE. |

Questions are limited to 4,000 characters. Missing snapshots, changed model configurations, a busy parent session, or conflicting idempotency IDs return 409. The global concurrency limit returns 429. Every SSE connection first sends cumulative state and does not depend on text fragments previously received by the client. The frontend merges by request ID and sequence number and discards stale callbacks when switching parents or clearing.

## Validation and references

Automated checks, real-model usage, and known limitations are documented in [VALIDATION.md](VALIDATION.md).

The independent-request design references the pinned [Grok CLI side-question implementation](https://github.com/superagent-ai/grok-cli/blob/fb97af83f06dca873281d60168430f06c8de6324/src/utils/side-question.ts), while run isolation references the pinned [OpenCode implementation](https://github.com/anomalyco/opencode/tree/b3f1a96c6dd7adeb28b36dd11add1998fc84d67b). ARTEX context uses norma's structured messages rather than rebuilding text from frontend logs.
