import { CronHubShell } from '../components/CronHubShell';
import RunnersTab from '../tabs/RunnersTab';

export default function RunnersPage() {
  return (
    <CronHubShell tab="runners">
      <RunnersTab />
    </CronHubShell>
  );
}
