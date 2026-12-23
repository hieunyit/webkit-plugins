import { CronHubShell } from '../components/CronHubShell';
import ExecutionsTab from '../tabs/ExecutionsTab';

export default function ExecutionsPage() {
  return (
    <CronHubShell tab="executions">
      <ExecutionsTab />
    </CronHubShell>
  );
}
