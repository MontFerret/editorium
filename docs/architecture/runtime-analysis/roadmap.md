# Implementation roadmap for runtime-aware language intelligence

These specifications extend the existing registration initiative. Each stage names an owner and an acceptance boundary. Model and effort are suggestions for implementation and independent review. Release owners decide whether a compatibility decision gates Beta. [Investigation and invariants](../runtime-aware-language-analysis.md#recommended-architecture-and-invariants) · [Core initiative](https://github.com/MontFerret/ferret/issues/1101)

### 1. Define what a runtime can promise about call resolution

**Owner and dependencies.** Core/Specs, starting with the existing descriptor and nominal-type designs. No dependency on an editor or protocol change. **Priority:** Beta blocker for public registration/schema decisions that become expensive to reverse. **Suggested model:** GPT-6.2 Astra, high reasoning. [Core #1102](https://github.com/MontFerret/ferret/issues/1102) · [Core #1103](https://github.com/MontFerret/ferret/issues/1103) · [Specs #1](https://github.com/MontFerret/specs/issues/1)

Specify effective scope (engine default, declared invocation profile, or partial), language/compiler compatibility, namespace identity and aliases, fixed/variadic arity, authored types/docs, capability visibility, and revision semantics. Distinguish unavailable metadata, incomplete visibility, explicit `any` and a proven missing callable. Explain how legacy registrations are represented. Reuse the API Reference representation where it can express the contract. Receiver descriptors, when approved, belong to their nominal type and exclude receiver/context from explicit arity.

**Acceptance.** Round-trip a private module containing an overload, a legacy arity-only entry and a type with unknown metadata. Describe the two native sessions with different registrations on one engine without certifying an inaccurate engine-wide catalog. Counts/arity remain usable without calling host code. Give old-reference compatibility fixtures and a recorded decision about what evidence permits a definitive diagnostic.

### 2. Derive native execution and analysis inputs from the same declarations

**Owner and dependencies.** Core, after step 1, using the registry, SDK, linking and reference-generation tasks. **Priority:** Beta for public embedding changes approved in step 1, pre-GA for language projection. **Suggested model:** GPT-6.2 Astra, high reasoning. [Registry](https://github.com/MontFerret/ferret/issues/1104) · [SDK](https://github.com/MontFerret/ferret/issues/1105) · [Linking](https://github.com/MontFerret/ferret/issues/1106) · [Reference generation](https://github.com/MontFerret/ferret/issues/1107)

Project immutable descriptors from effective registrations and let analysis consume their supported facts alongside its partial source snapshot. Give the language service a shared rule for definite host resolution and arity diagnostics. Preserve existing execution/error timing for clients that request only compilation or execution. An opaque session registrar can return partial support; never run arbitrary callbacks or sample outputs to populate the editor.

**Acceptance.** Compare registered, absent and wrong-arity calls with effective execution on a complete profile, and assert an indeterminate result on a partial one. Exercise UDF shadowing/aliases, incomplete input, mixed-case names, two session profiles and a same-name replacement with identical arities. Run concurrent readers and an invocation counter, retaining original dispatch behavior and previously supported registrations.

### Coordinate compatibility, in parallel with steps 1–2

**Owners and dependencies.** Wire, UAPI, Core adapter and ferretd. The [released column discrepancy](core-and-wire.md#diagnostic-coordinate-compatibility) is independently reproducible today. **Priority:** Beta blocker for freezing source coordinate semantics. **Suggested model:** GPT-6.2 Astra, high reasoning.

Document the existing producers, consumers and coordinate bases. Decide how an old peer can be identified or how a newly defined coordinate format can be negotiated without silently reinterpreting existing values. Specify zero-based UTF-16 columns and half-open ranges for editor-facing analysis, and keep source identity attached through any conversion. **Acceptance.** Include old/new producers and clients, ASCII EOF, supplementary characters, multibyte text and a non-byte-span producer. Verify the selected character and zero-width insertion point in each supported combination. For an unsupported coordinate convention return an explicit limitation rather than an invented span.

### 3. Export native descriptions and transport them over Wire

**Owner and dependencies.** UAPI can design its optional capability after step 1. Core's native adapter requires step 2 and that contract. Wire follows native export. **Priority:** settle public compatibility before freezing discovery; complete native/Wire parity pre-GA for runtime-aware clients. **Suggested model:** GPT-6.2 Astra, high reasoning. [UAPI #6](https://github.com/MontFerret/api/issues/6) · [Native adapter #1108](https://github.com/MontFerret/ferret/issues/1108) · [Wire #21](https://github.com/MontFerret/wire/issues/21)

Expose authorized metadata, completeness and freshness on the binding through additive discovery. Keep required `Runtime` and Wire v2 execution compatible. Define lifetime, invalidation or revalidation, bounded transport and cancellation, including a reconnect where the optional host instance ID is absent. Do not serialize handlers, parameter values, handles, implementation details or user source for discovery.

**Acceptance.** Native and Wire descriptors agree for rich, missing, empty, restricted, legacy and large catalogs. Test two clients, replacement during a multi-page fetch, cancelled retrieval, stale replies, and cleanup while Run/Debug stay usable. On an old v2 host the optional call returns `UNIMPLEMENTED` and subsequent Run succeeds on the same connection. Old clients can run on a new host. Persist both negotiated revisions and observable outcomes in conformance evidence.

### 4. Bind ferretd language projections to a client, source and target

**Owner and dependencies.** ferretd, after steps 2–3. The native path can qualify before the remote path. **Priority:** pre-GA for a selected-runtime analysis claim. **Suggested model:** GPT-6.2 Astra, high reasoning.

Adapt the existing language service and Core resolver to accept a resolved immutable environment per request. Reuse the existing runtime/workspace managers and the editor's selection. Provide an additive, versioned daemon client route; link the LSP adapter to the same authorized service when configured. Preserve a documented standalone mode. Accept current in-memory text and return correlated, structured diagnostics, completion edits, hover and signature results. Keep private overlays and cancellation scoped to a client, even when two clients share the URI, version and workspace. A per-launch override does not rewrite the workspace analysis selection. For attached daemons, identify and approve the daemon as a recipient before transferring a private overlay. Revalidate approval on replacement even when the remote host never receives source.

**Acceptance.** Reuse the [daemon reproductions](daemon-evidence.md). Add barriers for runtime switch or replacement during analysis, client version reuse after reopen, delayed old catalogs, cancellation during concurrent Run/Debug, workspace loss and client disconnect. Compare LSP and the public client on identical inputs, including a UTF-16 edit covering `a` after `🙂`. Assert no FQL execution, implicit save, leaked bindings or destruction of a peer's workspace. Record large-catalog and rapid-edit resource bounds before setting a default limit.

### 5. Qualify release combinations and prepare the editor fixtures

**Owner and dependencies.** Core/UAPI/Wire and ferretd release owners provide compatible artifacts after steps 2–4. Editorium owns the daemon pin, schema synchronization, native drivers and scenario oracles. **Priority:** pre-GA for claiming end-to-end support. **Suggested model:** GPT-6.2 Sol, high reasoning.

Publish a tested compatibility matrix for legacy, discovery-only and fully supported targets. Version the upstream artifacts and update the single Editorium pin through the normal generation and package checks. Run the same fixture against the embedded runtime and an independent Wire host. Lab can remain an independent consumer with its existing supported pins. The investigation's rejected cross-version handshake is a negative control, not a reason to change Lab's runtime abstraction.

**Acceptance.** Demonstrate native/Wire and LSP/daemon parity on the released artifacts. Preserve existing editor Run on an old peer and run a bundled-binary smoke. Land reusable fixture inputs and an opt-in scenario specification for step 6. Promote late-error and effective-profile controls from the [Core/Wire probe](core-and-wire.md) upstream and the stdio stale/Unicode controls to ferretd's suites. This step can finish before any editor advertises the capability.

### 6. Adopt the service in VS Code, JetBrains and Vim

**Owner and dependencies.** Editorium, after a qualified upstream pin from step 5. Migrations may proceed independently. **Priority:** editor-specific. **Suggested model:** GPT-6.2 Sol, high reasoning for native lifecycle and cancellation. [Existing VS Code/JetBrains issue](https://github.com/MontFerret/editorium/issues/37) · [Current editor evidence](editors.md)

VS Code connects the workspace analysis target to its language client and invalidates results when the applied selection changes. JetBrains gives the project language service an explicit analysis target separate from individual Run configurations and releases project resources under native lifecycles. Vim reuses its bridge for opt-in buffer requests and restricts attached-mode cleanup to caller-owned resources. Each editor shows capability loss or standalone behavior explicitly and accepts completion edits only on the originating buffer and target.

**Acceptance.** Promote the [opt-in editor experiment](editors.md) to shared native assertions as each editor adopts the service. Preserve existing enforcement policy until maintainers approve admission. Each native integration qualifies known and missing functions, accurate/unknown documentation, runtime switch, same-name host replacement, unsaved edits, unchanged saved-source Run, unavailable capability and recovery. In attached Vim, closing the buffer or bridge preserves another client's job and registration. Supply installed-editor evidence before advertising that integration. Leave full FQL intelligence unavailable on legacy hosts that cannot substantiate it.

### Optional follow-up. Host-specific analysis

**Owner and dependencies.** The requesting runtime, UAPI, Wire and ferretd, only after steps 1–4 expose a real unsupported environment. **Priority:** post-GA candidate. **Suggested model:** GPT-6.2 Astra, high reasoning.

Submit a reproducible counterexample where compatible local analysis plus authorized metadata cannot represent the host's semantics. If accepted, introduce optional, bounded read-only host analysis and an explicit client-approved destination. Use exact-binding validation and reapproval on destination replacement before sending unsaved text. Cover old-peer `UNIMPLEMENTED` followed by successful Run, producer-side UTF-16 conversion, zero bytes before approval, delayed replies and teardown. If no such counterexample exists, close this design question without adding the RPCs. Receiver invocation remains on its independently gated [Core roadmap](https://github.com/MontFerret/ferret/issues/1109).
