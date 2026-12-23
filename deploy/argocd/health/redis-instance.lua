-- Health of a RedisInstance (SPEC §10.5).
local health = {status = "Progressing", message = "Waiting for the Controller"}
local status = obj.status
if status == nil or status.observedGeneration ~= obj.metadata.generation then
  -- An invalid specification is never taken over, so its generation stays behind.
  if status ~= nil and status.phase == "Failed" then
    health.status = "Degraded"
    health.message = "The Controller cannot process the specification"
  else
    return health
  end
end
for _, condition in ipairs(status.conditions or {}) do
  if condition.type == "Ready" then
    health.message = condition.message or ""
    if condition.status == "True" then
      health.status = "Healthy"
    elseif status.phase == "Degraded" or status.phase == "Failed" then
      health.status = "Degraded"
    end
  end
end
return health
