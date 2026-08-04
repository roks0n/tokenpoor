# Go + Bubble Tea for the TUI

tokenpoor is a long-running TUI that concurrently polls several provider APIs and renders live countdowns. We chose Go with Bubble Tea over Rust/ratatui, TypeScript/Ink, and Python/Textual: Go gives a single static binary (install once, leave running), goroutines fit the per-provider polling model, and Bubble Tea is the most battle-tested TUI framework in that ecosystem. The runtime-dependency cost of Node/Python and the ceremony of Rust weren't worth it for an app that is mostly HTTP calls plus rendering.
