"""Six linked Grafana dashboards, driven only by numeric SSH aggregates."""

import json
from collect import DAY
from measures import Snapshot
from product_board import overview, growth, adoption
from business_board import revenue
from operations_board import quality, infrastructure

UID = "orbipin-overview"
SOURCE = {"type": "grafana-testdata-datasource", "uid": "orbipin-aggregate"}
COLORS = ("#66A3FF", "#38CA92", "#F4B35E", "#BA9FFB", "#FC7780", "#4DC8D2", "#B4CB66")
PAGES = (
    ("overview", "产品概览", overview),
    ("growth", "增长与留存", growth),
    ("adoption", "激活与使用", adoption),
    ("revenue", "订阅与收入", revenue),
    ("quality", "服务质量", quality),
    ("infrastructure", "资源与安全", infrastructure),
)


def frame(values):
    fields = [
        {"name": k, "config": {}, "values": v, "type": "time" if k == "Time" else "number"}
        for k, v in values.items()
    ]
    return {
        "refId": "A",
        "datasource": SOURCE,
        "scenarioId": "raw_frame",
        "rawFrameContent": json.dumps(
            [{"fields": fields, "length": len(fields[0]["values"])}], ensure_ascii=False, allow_nan=False
        ),
    }


class Board:
    def __init__(self, snapshot, slug, title):
        self.data = snapshot
        self.current = snapshot.current
        self.y = 0
        self.panels = []
        self.doc = {
            "uid": "orbipin-" + slug,
            "title": "OrbiPin · " + title,
            "schemaVersion": 41,
            "editable": False,
            "timezone": "utc",
            "timepicker": {"hidden": True},
            "refresh": "",
            "time": {"from": snapshot.days[0].isoformat(), "to": (snapshot.days[-1] + DAY).isoformat()},
            "panels": self.panels,
        }
        nav = ["**OrbiPin**"] + [
            f"**{t}**" if s == slug else f"[{t}](/d/orbipin-{s}/orbipin?kiosk)" for s, t, _ in PAGES
        ]
        self.note("　·　".join(nav) + snapshot.now.strftime("　　%Y-%m-%d %H:%M UTC"))
        if "product.observed_days" not in self.current:
            self.note("服务器仍使用旧版统计命令。可查看原有汇总，新增指标需升级服务和统计命令。")
        elif slug in ("adoption", "growth") and self.current["product.observed_days"] < 30:
            self.note(
                f"新统计已覆盖 {self.current['product.observed_days']} 个完整 UTC 日。尚未观测满的周期留空。"
            )
        if slug == "revenue" and not snapshot.dates:
            self.note("暂无商店或结算日报。请按 docs/analytics-imports.md 导入可用的报表。")

    def date(self, group):
        return self.data.dates.get(group, "尚未导入")

    def _add(self, kind, title, x, width, height, **attributes):
        self.panels.append(
            {
                "id": len(self.panels) + 1,
                "type": kind,
                "title": title,
                "gridPos": {"x": x, "y": self.y, "w": width, "h": height},
                **attributes,
            }
        )

    def row(self, title):
        self._add("row", title, 0, 24, 1, collapsed=False, panels=[])
        self.y += 1

    def note(self, text):
        self._add("text", "", 0, 24, 2, transparent=True, options={"mode": "markdown", "content": text})
        self.y += 2

    def stats(self, specs):
        self._group("stat", specs, 4)

    def plots(self, specs):
        self._group("timeseries", specs, 8)

    def bars(self, specs):
        self._group("bargauge", specs, max(6, 1 + (max(len(s[1]) for s in specs) * 3 + 1) // 2))

    def _group(self, kind, specs, height):
        width = 24 // len(specs)
        for i, spec in enumerate(specs):
            title, fields = spec[:2]
            unit = spec[2] if len(spec) > 2 else "locale"
            desc = spec[3] if len(spec) > 3 else ""
            if isinstance(fields, str):
                fields = [(title, fields)]
            self._show(kind, title, fields, unit, desc, i * width, width, height)
        self.y += height

    def _show(self, kind, title, measures, unit, description, x, width, height):
        trend = kind == "timeseries"
        vals = {}
        if trend:
            vals["Time"] = [int((day + DAY / 2).timestamp() * 1000) for day in self.data.days]
        overrides = []
        for i, (label, key) in enumerate(measures):
            if label in vals:
                raise ValueError("duplicate series")
            vals[label] = (
                [self.data.history.get(day, {}).get(key) for day in self.data.days]
                if trend
                else [self.current.get(key)]
            )
            color = COLORS[i % len(COLORS)]
            if label == "跳过":
                color = "#F4B35E"
            if kind == "stat":
                if any(
                    x in (label + title)
                    for x in ("失败", "错误", "异常", "流失", "耗尽", "超时", "沉默", "过期")
                ):
                    color = "#FC7780"
                elif "成功" in title or "接受" in title or label in ("接受", "完成") or "激活" in title:
                    color = "#38CA92"
            overrides.append(
                {
                    "matcher": {"id": "byName", "options": label},
                    "properties": [{"id": "color", "value": {"mode": "fixed", "fixedColor": color}}],
                }
            )
        defaults = {"unit": unit, "noValue": "无样本"}
        if unit == "percentunit":
            defaults["decimals"] = 2
        if unit == "currencyUSD":
            defaults["decimals"] = 4 if any(k == "business.unit_cost" for _, k in measures) else 2
        if kind == "bargauge":
            defaults["min"] = 0
            opts = {
                "text": {"titleSize": 13, "valueSize": 20},
                "displayMode": "basic",
                "showUnfilled": True,
                "namePlacement": "top",
                "valueMode": "color",
                "orientation": "horizontal",
            }
        elif kind == "stat":
            opts = {
                "graphMode": "none",
                "wideLayout": False,
                "orientation": "vertical",
                "textMode": "value" if len(measures) == 1 else "value_and_name",
                "justifyMode": "center",
                "colorMode": "value",
                "text": {"valueSize": 30 if len(measures) > 1 else 38, "titleSize": 13},
            }
        else:
            defaults["custom"] = {
                "drawStyle": "line",
                "lineWidth": 2,
                "showPoints": "always",
                "pointSize": 5,
                "spanNulls": False,
                "fillOpacity": 6,
                "axisSoftMin": 0,
            }
            opts = {
                "legend": {"displayMode": "list", "placement": "bottom", "showLegend": True},
                "tooltip": {"mode": "multi"},
            }
        if not trend:
            opts["reduceOptions"] = {"values": False, "calcs": ["last"], "fields": ""}
        self._add(
            kind,
            title,
            x,
            width,
            height,
            description=description,
            datasource=SOURCE,
            targets=[frame(vals)],
            fieldConfig={"defaults": defaults, "overrides": overrides},
            options=opts,
        )


def dashboards(report):
    snapshot = Snapshot(report)
    result = []
    for slug, title, render in PAGES:
        b = Board(snapshot, slug, title)
        render(b)
        result.append(b.doc)
    return result


def dashboard(report):
    return dashboards(report)[0]
