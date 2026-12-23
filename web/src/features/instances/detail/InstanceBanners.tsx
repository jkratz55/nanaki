import Alert from '@mui/material/Alert';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import { Link as RouterLink } from 'react-router';
import type { InstanceDetail } from '@/api/generated';
import { bannersOf } from './banners';

interface InstanceBannersProps {
  instance: InstanceDetail;
}

/** Points out what the user should know about the instance before anything else. */
export function InstanceBanners({ instance }: InstanceBannersProps) {
  const banners = bannersOf(instance);
  if (banners.length === 0) {
    return null;
  }
  return (
    <Stack sx={{ gap: 1, mb: 2 }}>
      {banners.map(({ key, severity, text, links }) => (
        <Alert key={key} severity={severity} role="status">
          {text}
          {links.map(({ label, to, isExternal }) => (
            <Link
              key={label}
              color="inherit"
              sx={{ ml: 2 }}
              {...(isExternal
                ? { href: to, target: '_blank', rel: 'noopener' }
                : { component: RouterLink, to })}
            >
              {label}
            </Link>
          ))}
        </Alert>
      ))}
    </Stack>
  );
}
