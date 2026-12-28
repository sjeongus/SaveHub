import { useState } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ArrowRight, Loader2 } from "lucide-react";
import { api } from "@/lib/api";
import { deviceKinds } from "@/lib/guides";
import { Crumbs, PageHeader } from "@/components/layout";
import { DeviceIcon } from "@/components/icons/devices";
import { ChoiceCard, NextButton } from "@/components/wizard";

export function AddDevicePage() {
  const [params] = useSearchParams();
  const peer = params.get("peer") || "";
  const [kind, setKind] = useState<string>("");
  const [name, setName] = useState(params.get("name") || "");
  const nav = useNavigate();
  const qc = useQueryClient();
  const k = deviceKinds.find((x) => x.id === kind);
  const create = useMutation({
    mutationFn: () => api.addDevice({ name: name.trim() || k!.label, os: k!.os, icon: k!.icon, syncthing_id: peer || undefined }),
    onSuccess: (d) => {
      qc.invalidateQueries();
      nav(`/devices/${encodeURIComponent(d.id)}/setup${k!.os ? "" : `?type=${k!.id}`}`);
    },
    onError: (e: Error) => toast.error(e.message),
  });
  return (
    <>
      <Crumbs items={[{ label: "Devices", to: "/" }, { label: "Add a device" }]} />
      <PageHeader title={peer ? `Add ${name || "this device"}` : "Add a device"} subtitle="Tell SaveHub what it is. It then shows exactly what to do, step by step." />
      <div className="max-w-3xl space-y-6">
        <div>
          <div className="mb-3 text-sm font-medium">What kind of device is it?</div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            {deviceKinds.map((d) => (
              <ChoiceCard key={d.id} selected={kind === d.id} onClick={() => setKind(d.id)} icon={<DeviceIcon kind={d.icon} className="size-5" />} title={d.label} hint={d.hint} />
            ))}
          </div>
        </div>
        {k && (
          <div>
            <div className="mb-2 text-sm font-medium">What should we call it?</div>
            <input
              autoFocus
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={k.id === "android" ? "e.g. AYN Thor" : k.id === "handheld" ? "e.g. RG35XX" : k.id === "handheldpc" ? "e.g. Steam Deck" : "e.g. Living room PC"}
              className="h-11 w-full max-w-md rounded-xl border bg-background/60 px-4 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
              onKeyDown={(e) => e.key === "Enter" && name.trim() && create.mutate()}
            />
            <div>
              <NextButton disabled={!name.trim() || create.isPending} onClick={() => create.mutate()}>
                {create.isPending ? <Loader2 className="animate-spin" /> : null} Continue <ArrowRight />
              </NextButton>
            </div>
          </div>
        )}
      </div>
    </>
  );
}
