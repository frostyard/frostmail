import type { Connection } from "../data/stores";

/** What a window shows when it cannot reach maild. */
export function connectionText(connection: Connection): string {
  if (connection.state === "store-too-new") {
    return "This mail store was written by a newer version of Frostmail. Update Frostmail, or restore the backup you made before updating.";
  }
  return connection.state === "lost" ? `Reconnecting to maild… (${connection.reason})` : "Connecting to maild…";
}
