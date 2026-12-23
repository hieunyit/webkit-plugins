import { CronHubShell } from '../components/CronHubShell';
import JobsTab from '../tabs/JobsTab';

export default function JobsPage() {
  return (
    <CronHubShell tab="jobs">
      <JobsTab />
    </CronHubShell>
  );
}
