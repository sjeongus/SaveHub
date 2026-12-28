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
import { WelcomePage } from "@/pages/welcome";
import { AddDevicePage } from "@/pages/add-device";
import { DeviceSetupPage } from "@/pages/device-setup";
import { MoveDevicePage } from "@/pages/move-device";

const qc = new QueryClient({ defaultOptions: { queries: { staleTime: 4000, refetchOnWindowFocus: true } } });

export default function App() {
  return (
    <QueryClientProvider client={qc}>
      <TooltipProvider>
        <BrowserRouter>
          <Routes>
            <Route element={<Layout />}>
              <Route index element={<DevicesPage />} />
              <Route path="welcome" element={<WelcomePage />} />
              <Route path="devices/new" element={<AddDevicePage />} />
              <Route path="devices/:id/setup" element={<DeviceSetupPage />} />
              <Route path="devices/:id/move" element={<MoveDevicePage />} />
              <Route path="devices/:id" element={<DevicePage />} />
              <Route path="devices/:id/systems/:sys" element={<SystemPage />} />
              <Route path="games/:gid" element={<GamePage />} />
              <Route path="conflicts" element={<ConflictsPage />} />
              <Route path="activity" element={<ActivityPage />} />
              <Route path="setup" element={<SetupPage />} />
            </Route>
          </Routes>
        </BrowserRouter>
        <Toaster theme="dark" richColors position="bottom-right" mobileOffset={{ bottom: "calc(var(--bottom-nav) + 12px)" }} toastOptions={{ className: "!rounded-xl" }} />
      </TooltipProvider>
    </QueryClientProvider>
  );
}
