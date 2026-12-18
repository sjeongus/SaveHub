import { BrowserRouter, Route, Routes } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Toaster } from "sonner";
import { TooltipProvider } from "@/components/ui/tooltip";
import { Layout } from "@/components/layout";
import { DevicesPage } from "@/pages/devices";
import { DevicePage } from "@/pages/device";
import { SystemPage } from "@/pages/system";
import { GamePage } from "@/pages/game";
import { ConflictsPage } from "@/pages/conflicts";
import { ActivityPage } from "@/pages/activity";
import { SetupPage } from "@/pages/setup";

const qc = new QueryClient({ defaultOptions: { queries: { staleTime: 4000, refetchOnWindowFocus: true } } });

export default function App() {
  return (
    <QueryClientProvider client={qc}>
      <TooltipProvider>
        <BrowserRouter>
          <Routes>
            <Route element={<Layout />}>
              <Route index element={<DevicesPage />} />
              <Route path="devices/:id" element={<DevicePage />} />
              <Route path="devices/:id/systems/:sys" element={<SystemPage />} />
              <Route path="games/:gid" element={<GamePage />} />
              <Route path="conflicts" element={<ConflictsPage />} />
              <Route path="activity" element={<ActivityPage />} />
              <Route path="setup" element={<SetupPage />} />
            </Route>
          </Routes>
        </BrowserRouter>
        <Toaster theme="dark" richColors position="bottom-right" toastOptions={{ className: "!rounded-xl" }} />
      </TooltipProvider>
    </QueryClientProvider>
  );
}
