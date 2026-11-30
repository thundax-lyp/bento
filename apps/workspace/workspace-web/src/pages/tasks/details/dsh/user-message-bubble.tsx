// Adapted from DeepSeek Harness 841f76d3c51966375ebed9b25512ebce4ac02079. See LICENSE in this directory.
/** Shared user-message background, typography, and content inset. */
import type { ComponentPropsWithoutRef } from 'react';

/** Native div attributes for user-authored message content. */
export type UserMessageBubbleProps = ComponentPropsWithoutRef<'div'>;

/**
 * Render user-style message content without row placement or actions.
 * @param props - Native div attributes and the caller-owned content.
 * @returns A theme-aware message surface that wraps its content.
 */
export function UserMessageBubble({
    className,
    ...props
}: UserMessageBubbleProps) {
    return (
        <div
            {...props}
            className={['dsh-user-message-bubble', className]
                .filter(Boolean)
                .join(' ')}
        />
    );
}
