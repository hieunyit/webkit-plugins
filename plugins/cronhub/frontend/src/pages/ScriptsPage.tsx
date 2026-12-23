import { CronHubShell } from '../components/CronHubShell';
import ScriptsTab from '../tabs/ScriptsTab';

export default function ScriptsPage() {
  return (
    <CronHubShell tab="scripts">
      <ScriptsTab />
    </CronHubShell>
  );
}
