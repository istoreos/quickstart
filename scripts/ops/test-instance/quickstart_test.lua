module("luci.controller.quickstart_test", package.seeall)

function index()
    -- Inherit the normal admin login; keep the test entry out of the main menu.
    entry({"admin", "quickstart_test"}, call("render_test")).leaf = true
end

function render_test()
    local lang = require("luci.i18n").translate("quickstart_vue_lang")
    if lang == "quickstart_vue_lang" or lang == "" then lang = "en" end
    luci.template.render("quickstart_test/main", {
        prefix = luci.dispatcher.build_url("admin", "quickstart_test"),
        lang = lang
    })
end
