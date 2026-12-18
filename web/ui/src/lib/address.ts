import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";

const localHosts = ["localhost", "127.0.0.1", "[::1]", "::1"];

/**
 * The address other devices (like the SaveHub app on a handheld) use to reach
 * SaveHub. When this page is opened on the SaveHub machine itself (localhost),
 * that's the machine's LAN address; otherwise it's the address in the browser.
 */
export function useHubAddress() {
  const q = useQuery({ queryKey: ["address"], queryFn: api.address, staleTime: 60_000 });
  const here = typeof window !== "undefined" ? window.location : null;
  const local = !here || localHosts.includes(here.hostname);
  const url = !local ? here!.origin : (q.data?.urls[0] ?? here?.origin ?? "");
  return { url, local, info: q.data, others: local ? (q.data?.urls.slice(1) ?? []) : [] };
}
