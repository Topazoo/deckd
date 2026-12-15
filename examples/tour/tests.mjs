// A CI dashboard with five simulated test suites. Tap Replay to run the demo again.
import { page, tile, run } from "../../sdk/typescript/deckd.mjs";
const gauge = (s) => ({
    title: s.name, style: "dial",
    progress: s.done / s.total,
    colors: ["#9E75FF", "#00DCFF", "#41F7A4"]
});
let start = Date.now();
const names = ["Lint", "Unit", "API", "UI", "E2E"];
const dashboard = page("tests", () => {
    const elapsed = Math.max(0, Date.now() - start);
    const suites = names.map((name, i) => {
        const total = [32, 78, 54, 48, 24][i];
        const done = Math.floor(total * Math.min(1, elapsed / (1000 + i * 650)));
        return { name, done, total };
    });
    const finished = suites.filter(s => s.done === s.total).length;
    const done = suites.reduce((a, s) => a + s.done, 0);
    const total = suites.reduce((a, s) => a + s.total, 0);
    return {
        title: "Test run", subtitle: "Demo",
        keys: [
            { title: "Passed", style: "meter", reading: String(done), progress: done / total,
                colors: ["#B890FF", "#48EFDB"], refresh: 0.1 },
            { id: "suites", title: String(finished) + "/5", style: "number", subtitle: "Suites" },
            { title: "Replay", icon: "clock-counter-clockwise",
                onPress: () => { start = Date.now(); } },
            ...suites.map(gauge),
            ...suites.map((s) => {
                const pass = s.done === s.total;
                return {
                    id: "result-" + s.name.toLowerCase(),
                    title: pass ? "Passed" : "Running",
                    subtitle: s.done + " of " + s.total,
                    icon: pass ? "check-circle" : "circle-notch",
                    spin: !pass, status: pass ? "done" : "busy"
                };
            })
        ]
    };
}, { onCall: "yield", onShow: () => { start = Date.now(); } });
tile("open", () => ({ title: "Tests", icon: "list-checks", opens: dashboard }));
run();
