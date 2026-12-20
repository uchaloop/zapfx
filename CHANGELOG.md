# Changelog

All notable changes to this module are documented in this file.

Entries are grouped by version and change type, with the newest version first.

## [Unreleased]

## [0.1.0] - 2026-12-20

### Added

- A native `*zap.Logger` per Fx application and a child logger for Fx events.
- JSON output to stdout in Open and Elastic formats.
- Configurable log level, caller information and native zap options.
- Configuration validation that reports format and enabled buffer errors together.
- Optional stdout buffering with configurable size and flush interval, renewed after each successful start.
- Shutdown flushing through Fx with a fallback when the stop hook is skipped.

[Unreleased]: https://github.com/uchaloop/zapfx/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/uchaloop/zapfx/releases/tag/v0.1.0
