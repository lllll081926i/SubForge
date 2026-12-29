script_name = "清理首尾空格"
script_description = "清理所选对白两端的空格和制表符"
script_version = "1.0"

local function trim(subs, sel)
    for _, i in ipairs(sel) do
        local line = subs[i]
        if line.class == "dialogue" and not line.comment then
            line.text = line.text:gsub("^%s+", ""):gsub("%s+$", "")
            subs[i] = line
        end
    end
end

aegisub.register_macro(script_name, script_description, trim)
