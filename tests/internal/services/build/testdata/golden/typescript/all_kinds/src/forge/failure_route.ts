// failure_route.ts decides where a run goes when a step fails. on_fail "route(<id>)" opens only the edge to that
// failure step; blank and "stop" end the run at the failed step.

import type { NodeDefinition } from "./node_context.ts";

// routePrefix and routeSuffix wrap the node a failed step routes to: route(<id>).
const routePrefix = "route(";
const routeSuffix = ")";

// codesWithoutRoute stop the run whatever on_fail says: a person has not answered yet, the budget is used up, the
// run was cancelled, or a simulation plays that the process died. budget_exceeded and run_cancelled are reserved.
const codesWithoutRoute = ["awaiting_approval", "budget_exceeded", "run_cancelled", "simulated_kill"];

// routeTargetOf returns <id> of on_fail "route(<id>)", or undefined for blank and stop.
export function routeTargetOf(definition: NodeDefinition): string | undefined {
  const onFail = definition.on_fail ?? "";
  if (!onFail.startsWith(routePrefix) || !onFail.endsWith(routeSuffix)) {
    return undefined;
  }
  return onFail.slice(routePrefix.length, onFail.length - routeSuffix.length);
}

// failureRouteOf returns the failure step that runs after an error with this code, or undefined when the run stops.
export function failureRouteOf(definition: NodeDefinition, errorCode: string | undefined): string | undefined {
  if (errorCode !== undefined && codesWithoutRoute.includes(errorCode)) {
    return undefined;
  }
  return routeTargetOf(definition);
}
