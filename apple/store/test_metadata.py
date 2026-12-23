"""Offline checks for candidate storefront text and review instructions."""

import json
import plistlib
import re
import unittest
from pathlib import Path

STORE = Path(__file__).resolve().parent
SHARED = STORE.parent / "OrbiPinShared"
RESOURCES = SHARED / "Resources"
CORE = STORE.parent / "OrbiPinCore" / "Sources"
LOCALES = {"en-US": "en", "zh-Hans": "zh-Hans"}


def strings(locale, table):
    source = (RESOURCES / f"{locale}.lproj" / f"{table}.strings").read_text(encoding="utf-8")
    return dict(re.findall(r'^"([^"]+)"\s*=\s*"([^"]*)";', source, re.MULTILINE))


def example_titles(locale):
    source = (CORE / "StarterCards.swift").read_text(encoding="utf-8")
    titles = re.findall(r'case \.(\w+):\s+title = zh \? "([^"]+)" : "([^"]+)"', source)
    return {key: zh if locale == "zh-Hans" else en for key, zh, en in titles}


class StoreDraftTests(unittest.TestCase):
    def test_localized_fields(self):
        for locale, resources in LOCALES.items():
            with self.subTest(locale=locale):
                draft = json.loads((STORE / locale / "metadata.json").read_text(encoding="utf-8"))
                self.assertEqual(draft["name"], "OrbiPin")
                for field, limit in (("name", 30), ("subtitle", 30),
                                     ("promotionalText", 170), ("description", 4000)):
                    value = draft[field]
                    self.assertTrue(value and value == value.strip(), field)
                    self.assertLessEqual(len(value), limit, field)
                    self.assertNotRegex(value, r"<[^>]+>|\b(?:TODO|TBD)\b")
                self.assertEqual(draft["supportURL"], "https://orbipin.oines.dev/support")
                self.assertEqual(draft["privacyPolicyURL"], "https://orbipin.oines.dev/privacy")
                terms = draft["keywords"].split(",")
                self.assertLessEqual(len(draft["keywords"].encode("utf-8")), 100)
                self.assertEqual(len(set(k.casefold() for k in terms)), len(terms))
                for term in terms:
                    self.assertEqual(term, term.strip())
                    self.assertGreater(len(term), 2)
                    self.assertNotIn("orbipin", term.casefold())
                starters = strings(resources, "Starters")
                controls = strings(resources, "Localizable")
                for label in (starters["browse"], starters["title"], controls["agents.add"],
                              controls["manage.agents"],
                              strings(resources, "Automations")["list.title"]):
                    self.assertIn(label, draft["description"])
                self.assertNotRegex(draft["description"], r"Removed [Cc]ards|已移除卡片|设置 → 自动化|Example Programs|示例程序")
                titles = example_titles(resources)
                self.assertEqual(set(titles), {"word", "focus", "counter", "checklist"})
                for title in titles.values():
                    self.assertIn(title, draft["description"])
                details = ("all four work offline", "doesn’t ring or start a Live Activity") if resources == "en" else (
                    "四个示例都能离线使用", "不会响铃，也不会启动实时活动")
                for text in details:
                    self.assertIn(text, draft["description"])
                self.assertNotRegex(draft["description"], r"using the other three examples require|使用专注计时、计数器和出门清单需要联网")

    def test_review_instructions(self):
        notes = (STORE / "review-notes.txt").read_text(encoding="utf-8")
        self.assertLessEqual(len(notes.encode("utf-8")), 4000)
        self.assertNotRegex(notes, r"https?://\S+/s/|Bearer\s+\S+|\b(?:TODO|TBD)\b")
        labels = strings("en", "Starters")
        for key in ("browse", "title", "add", "open"):
            self.assertIn(labels[key], notes)
        controls = strings("en", "Localizable")
        for key in ("device.settings", "manage.agents", "agents.add", "agents.generate",
                    "agents.revoke", "agent.create", "agent.copy", "widgets.install",
                    "manage.permissions", "account.delete"):
            self.assertIn(controls[key], notes)
        for label in (*example_titles("en").values(), strings("en", "Previews")["pause"], strings("en", "Clocks")["title"]):
            self.assertIn(label, notes)
        examples = (CORE / "StarterCards.swift").read_text(encoding="utf-8")
        for key in ("show", "hide", "next", "start", "pause", "resume", "reset"):
            label = re.search(rf'"{key}":\s*\.string\(zh \? "[^"]+" : "([^"]+)"\)', examples)
            self.assertIsNotNone(label, key)
            self.assertIn(label.group(1), notes)
        programs = strings("en", "Automations")
        for key in ("list.title", "history.title", "enabled", "delete"):
            self.assertIn(programs[key], notes)
        self.assertNotRegex(notes, r"Settings → Automations|version history|rollback|Removed [Cc]ards")
        self.assertNotRegex(notes, r"Example Programs|Copy Creation Prompt|does not execute downloaded scripts")
        self.assertNotRegex(notes, r"Automations → Counter|Start 25 min|The other examples offer layout previews")
        for disclosure in ("Try all four widgets offline", "does not ring or start a Live Activity",
                           "without creating or linking an automation", "does not replace older automations",
                           "download JavaScript", "sandbox on the device", "cannot call system APIs",
                           "individual approval", "access the network or load remote images"):
            self.assertIn(disclosure, notes)

    def test_offline_entry_points(self):
        for view in ("AccountView", "ProgramLibrary"):
            with self.subTest(view=view):
                source = (SHARED / "Sources" / f"{view}.swift").read_text(encoding="utf-8")
                self.assertIn("StarterGallery(", source)
                if view == "AccountView":
                    self.assertIn("StarterGallery(session: nil", source)
        gallery = (SHARED / "Sources" / "StarterGallery.swift").read_text(encoding="utf-8")
        self.assertIn("StarterCard.Kind.allCases", gallery)
        self.assertIn("WidgetRuntime.trial(", gallery)
        self.assertIn("client.installStarter(", gallery)
        examples = (CORE / "StarterCards.swift").read_text(encoding="utf-8")
        self.assertIn('post("surfaces"', examples)
        self.assertIn("surface.programId == nil", examples)
        self.assertIn("surface.script != nil", examples)
        self.assertNotIn('post("examples/', examples)

    def test_privacy_questionnaire_matches_native_surfaces(self):
        questionnaire = (STORE / "privacy.md").read_text(encoding="utf-8")
        for term in ("JavaScript", "无法调用系统操作、访问网络或加载远程图片", "APNs",
                     "24 小时", "地图快照", "联系人", "四个内置示例均可离线试用",
                     "不会创建或绑定自动化", "旧版已安装的云端示例及其数据不会自动替换"):
            self.assertIn(term, questionnaire)
        self.assertNotRegex(questionnaire, r"未读取通讯录|当前无照片上传|请求推送只含通用文案")

    def test_device_request_services_have_localized_usage_descriptions(self):
        app = STORE.parent / "OrbiPinApp"
        def plist(name):
            return plistlib.loads((app / name).read_bytes())

        signed = plist("OrbiPinApp.entitlements")
        self.assertEqual(set(signed), {"com.apple.developer.applesignin",
                                       "com.apple.security.application-groups", "aps-environment"})
        info = plist("Info.plist")
        usage = {"NSLocationWhenInUseUsageDescription", "NSCalendarsFullAccessUsageDescription",
                 "NSCalendarsWriteOnlyAccessUsageDescription", "NSRemindersFullAccessUsageDescription",
                 "NSAlarmKitUsageDescription"}
        self.assertEqual({key for key in info if key.endswith("UsageDescription")}, usage)
        for key in usage:
            self.assertTrue(info[key].strip())
            for locale in LOCALES.values():
                labels = (app / "Resources" / f"{locale}.lproj" / "InfoPlist.strings").read_text(encoding="utf-8")
                self.assertRegex(labels, rf'(?m)^"{key}"\s*=\s*"[^"]+";')


if __name__ == "__main__":
    unittest.main()
