// Optional compile-only smoke test. No Node type packages required.
// tsc --strict --noEmit --target es2022 --module nodenext api.test.mts
import { easel, page, sketch, type Board, type EaselResponse, type Panel } from "./deckd.mjs";

// Never opened or published. Compile this code against the declaration file.
export async function typeCheck() {
  const detail: Panel = {
    title: "Queue",
    kind: "trend",
    nodes: [{ id: "depth", label: "Jobs", sample: { values: [4, 8, 6], at: "2026-01-01T00:00:00Z" } }],
  };
  const board: Board = {
    id: "demo-queue", title: "Pending work", purpose: "How much is still waiting?",
    ...sketch().curve(0, 39, 20, 5, 40, 36, 70, 10, "#0099FF", 2)
      .value(70, 6, "jobs").hotspot(3, 0, { id: "jobs", label: "Jobs", value: "6", child: detail }).build(),
  };
  const queue = page<{ name: string }>("queue", (_, args) => ({ title: args.name, stay: true }), {
    onCall: "yield",
    onSuspend: ({ args, deck }) => {
      const name: string | undefined = args.name;
      const callActive: boolean = deck.call.inCall;
      void [name, callActive];
    },
  });
  queue.with({ name: "Builds" });
  const image: Uint8Array = await easel.render(board);
  const status: EaselResponse = await easel.draw(board);
  if (status.visible) await easel.follow(board.id, status.cursor ?? 0);
  await easel.patch(board.id, { path: ["jobs"], revision: status.revision, value: "4" });
  await easel.clear(board.id);
  return image;
}
