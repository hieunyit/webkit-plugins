import { CronHubShell } from '../components/CronHubShell';
import SettingsTab from '../tabs/SettingsTab';

export default function SettingsPage() {
  return (
    <CronHubShell tab="settings">
      <SettingsTab />
    </CronHubShell>
  );
}
