import type { TaskEvent } from '@workspace-web/api.ts';
import { checkLabels, taskEventLabels } from '../labels.ts';
import { UserMessageBubble } from './dsh/user-message-bubble.tsx';

export function TaskConversation({ events }: { events: readonly TaskEvent[] }) {
    return (
        <ol className="space-y-4">
            {events.map((event) => (
                <li
                    key={event.id}
                    className={
                        event.kind === 'user_message'
                            ? 'ml-auto max-w-[90%] text-sm'
                            : 'text-sm'
                    }
                >
                    <p className="mb-1 font-medium">
                        {taskEventLabels[event.kind]}
                    </p>
                    {event.kind === 'user_message' ? (
                        <UserMessageBubble>{event.text}</UserMessageBubble>
                    ) : (
                        <p className="break-words whitespace-pre-wrap">
                            {event.text}
                        </p>
                    )}
                    {event.check && (
                        <p className="break-words whitespace-pre-wrap">
                            {checkLabels[event.check.status]}
                            {event.check.output
                                ? ' · ' + event.check.output
                                : ''}
                        </p>
                    )}
                </li>
            ))}
        </ol>
    );
}
