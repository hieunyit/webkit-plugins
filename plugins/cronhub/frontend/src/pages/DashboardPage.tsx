import { CronHubShell } from '../components/CronHubShell';
import DashboardTab from '../tabs/DashboardTab';

export default function DashboardPage() {
  return (
    <CronHubShell tab="dashboard">
      <DashboardTab />
    </CronHubShell>
  );
}
