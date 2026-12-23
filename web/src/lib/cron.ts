const everyDay = '* * *';
const weekdays = [
  'Sunday',
  'Monday',
  'Tuesday',
  'Wednesday',
  'Thursday',
  'Friday',
  'Saturday',
  'Sunday',
];

/** Whether an expression has the five fields that Dragonfly expects. */
export function isCron(expression: string): boolean {
  return /^[\d*,/\-A-Za-z]+( +[\d*,/\-A-Za-z]+){4}$/.test(expression.trim());
}

/**
 * Says in words when a cron expression applies, such as "Every 6 hours". Returns null for the
 * less common ones.
 */
export function describeCron(expression: string): string | null {
  const [minute = '', hour = '', ...days] = expression.trim().split(/ +/);
  const date = days.join(' ');
  const minutes = /^\*\/(\d+)$/.exec(minute)?.[1];
  const hours = /^\*\/(\d+)$/.exec(hour)?.[1];
  if (date === everyDay && hour === '*') {
    if (minute === '*') {
      return 'Every minute';
    }
    if (minutes !== undefined && dividesEvenly(minutes, 60)) {
      return `Every ${minutes} minutes`;
    }
  }
  if (!isNumber(minute, 59)) {
    return null;
  }
  const past = minute.padStart(2, '0');
  if (date === everyDay && hour === '*') {
    return Number(minute) === 0 ? 'Every hour' : `Every hour, at ${past} minutes past`;
  }
  if (date === everyDay && hours !== undefined && dividesEvenly(hours, 24)) {
    const rest = Number(minute) === 0 ? '' : `, at ${past} minutes past`;
    return `Every ${hours} hours${rest}`;
  }
  if (!isNumber(hour, 23)) {
    return null;
  }
  const time = `${hour.padStart(2, '0')}:${past} UTC`;
  if (date === everyDay) {
    return `Every day at ${time}`;
  }
  const weekday = /^\* \* ([0-7])$/.exec(date)?.[1];
  return weekday === undefined ? null : `Every ${weekdays[Number(weekday)] ?? ''} at ${time}`;
}

function isNumber(text: string, max: number): boolean {
  return /^\d{1,2}$/.test(text) && Number(text) <= max;
}

/** Otherwise, the last interval of an hour or a day is shorter than the others. */
function dividesEvenly(text: string, total: number): boolean {
  const interval = Number(text);
  return interval > 1 && interval < total && total % interval === 0;
}
