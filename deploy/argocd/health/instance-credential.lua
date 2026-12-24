-- Health of an InstanceCredential (SPEC §10.5). It has no phase. Its password can be used as soon
-- as it was accepted; only the copy in the Key Vault may be missing for longer.
local health = {status = "Progressing", message = "Waiting for the Controller"}
local status = obj.status
if status == nil or status.observedGeneration ~= obj.metadata.generation then
  return health
end
-- Somebody has to do something about these.
local failures = {
  Forbidden = true, AuthenticationFailed = true, RequestFailed = true, Disabled = true,
  SecretOwnedByOther = true, SecretMissing = true, SecretCorrupt = true,
}
for _, condition in ipairs(status.conditions or {}) do
  if condition.type == "Ready" then
    health.message = condition.message or ""
    if condition.status == "True" then
      health.status = "Healthy"
    elseif failures[condition.reason] then
      health.status = "Degraded"
    end
  end
end
return health
