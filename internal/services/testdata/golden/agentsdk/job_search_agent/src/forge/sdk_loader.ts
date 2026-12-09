// sdk_loader.ts — the only file that names the Agent SDK package. It loads it with import(), so
// --check and every test run without any npm package installed.
import { AgentSetupError } from "./agent_types.ts";
import type { AgentSdkModule } from "./agent_types.ts";

// agentSdkPackageName is the package the compiled project runs on.
const agentSdkPackageName = "@anthropic-ai/claude-agent-sdk";

// loadAgentSdk loads the SDK. A package that cannot be loaded is a setup error with the install hint.
// The package name can be given so a test can try a package that does not exist.
export async function loadAgentSdk(packageName: string = agentSdkPackageName): Promise<AgentSdkModule> {
  try {
    return (await import(packageName)) as AgentSdkModule;
  } catch {
    throw new AgentSetupError(`${agentSdkPackageName} is not installed; run npm install`);
  }
}
