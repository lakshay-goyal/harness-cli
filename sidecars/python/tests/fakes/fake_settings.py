"""Gives a test its own home and its own policy folders, so no test looks at the settings of the computer it runs on."""

from pathlib import Path

from forge_sidecar.telemetry_settings import PolicyPlaces

# A home and a policy folder that do not exist, so the settings of this computer do not count.
EMPTY_HOME = "/no-such-folder/home"
NO_POLICY = PolicyPlaces(managed_folder=Path("/no-such-folder/managed"), device_policy_folder=None)
# What Forge gives a host (openrouteradapters.SidecarEnvironment): its own address and the user's key.
FORGE_PROVIDER = {
    "ANTHROPIC_BASE_URL": "https://openrouter.ai/api", "ANTHROPIC_AUTH_TOKEN": "test-key", "ANTHROPIC_API_KEY": "",
    "CLAUDE_CODE_USE_BEDROCK": "", "CLAUDE_CODE_USE_VERTEX": "",
}


class FakeSettings:
    """The places of one test: an empty home, no managed settings, and the environment of a host that Forge started.

    Every path is inside root.
    """

    def __init__(self, root: Path) -> None:
        self.root = root
        self.environment = {**FORGE_PROVIDER, "HOME": str(root / "home")}
        self.places = PolicyPlaces(managed_folder=root / "managed", device_policy_folder=root / "device")

    def write(self, path: str, text: str) -> None:
        """Writes one file below root."""
        target = self.root / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(text, encoding="utf-8")
