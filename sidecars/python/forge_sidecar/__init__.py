"""Forge's Python sidecar host.

Forge (Go) starts this package with `python -m forge_sidecar` and talks to it with JSON-RPC 2.0 over stdin and
stdout (the protocol in sidecars/protocol/). The host runs Claude Agent SDK sessions for Forge and asks Forge's
gate before every tool call.
"""
