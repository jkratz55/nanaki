-- Health of a Dragonfly resource (SPEC §10.5). The operator reports nothing but a phase.
local phase = obj.status and obj.status.phase
if phase == "Ready" or phase == "ready" then
  return {status = "Healthy", message = ""}
end
if phase == "NotReady" then
  return {status = "Degraded", message = "The operator reports that the instance is not ready"}
end
return {status = "Progressing", message = phase or "Waiting for the Dragonfly operator"}
