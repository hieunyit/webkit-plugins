import { CronHubShell } from '../components/CronHubShell';
import CalendarTab from '../tabs/CalendarTab';

export default function CalendarPage() {
  return (
    <CronHubShell tab="calendar">
      <CalendarTab />
    </CronHubShell>
  );
}
