import { CronHubShell } from '../components/CronHubShell';
import IncidentsTab from '../tabs/IncidentsTab';

export default function IncidentsPage() {
  return (
    <CronHubShell tab="incidents">
      <IncidentsTab />
    </CronHubShell>
  );
}
