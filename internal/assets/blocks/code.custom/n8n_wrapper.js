// Forge code.custom: input and inputs hold the first incoming item's fields, plus items (every incoming item) when
// the item has no items field of its own; items is the list of incoming fields, not n8n's {json} wrappers (use
// $input for those). context is empty in n8n. The result becomes n8n items.
const forgeIncoming = $input.all().map((item) => item.json);
const input = Object.assign({ items: forgeIncoming }, forgeIncoming[0] || {});
const inputs = input;
const items = forgeIncoming;
const forgeResult = await (async () => {
/*__FORGE_SOURCE__*/
if (typeof body === "function") { return await body(inputs, {}); }
})();
const forgeIsPlainObject = (value) => value !== null && typeof value === "object" && !Array.isArray(value);
const forgeIsN8nItem = (value) => forgeIsPlainObject(value) && forgeIsPlainObject(value.json) &&
  Object.keys(value).every((key) => key === "json" || key === "binary" || key === "pairedItem");
const forgeItem = (value) => {
  if (forgeIsN8nItem(value)) return value;
  if (forgeIsPlainObject(value)) return { json: value };
  if (value === undefined || value === null) return { json: {} };
  return { json: { value } };
};
return Array.isArray(forgeResult) ? forgeResult.map(forgeItem) : [forgeItem(forgeResult)];
