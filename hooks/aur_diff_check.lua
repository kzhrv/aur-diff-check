-- Load this from trusted yay configuration, never from an AUR repository.
-- Requires yay's AURReview event with its versioned review_path JSON payload.
local M = {}
local configured = false

local function quote(s)
  assert(type(s) == "string" and not s:find("%z"), "invalid command argument")
  return "'" .. s:gsub("'", "'\\''") .. "'"
end

function M.setup(opts)
  assert(not configured, "aur-diff-check hook already configured")
  opts = opts or {}
  local args = { quote(opts.review_bin or "aur-diff-review") }
  if opts.api_key_file then
    args[#args + 1] = "--api-key-file " .. quote(opts.api_key_file)
  end
  if opts.model then args[#args + 1] = "--model " .. quote(opts.model) end
  if opts.timeout then args[#args + 1] = "--timeout " .. quote(opts.timeout) end
  if opts.max_diff_bytes then
    args[#args + 1] = "--max-diff-bytes " .. quote(tostring(opts.max_diff_bytes))
  end
  local prefix = table.concat(args, " ")
  yay.create_autocmd("AURReview", {
    desc = "score yay's recipe diffs, render the batch, and ask once",
    callback = function(event)
      assert(type(event.data.review_path) == "string",
        "aur-diff-check needs yay's updated AURReview diff payload")
      -- Yay owns this private file and removes it after callbacks finish.
      -- Diffs and keys are never shell arguments; the helper never accesses Git.
      if os.execute(prefix .. " --input " .. quote(event.data.review_path)) ~= 0 then
        yay.abort("aur-diff-check: review aborted or failed")
      end
      return true -- Yay will recheck the files and then update AUR_SEEN.
    end,
  })
  configured = true
  -- No diff_menu override: yay suppresses its native diff review whenever an
  -- AURReview handler is registered, independently of CLI menu flags.
end

return M
