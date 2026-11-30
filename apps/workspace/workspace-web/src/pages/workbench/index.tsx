import type { Session } from '@workspace-web/api.ts';
import { ApiError, logout, sessionQuery } from '@workspace-web/api.ts';
import { Button, Notice } from '@workspace-web/ui.tsx';
import { useState, useSyncExternalStore } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
    Link,
    Navigate,
    NavLink,
    Outlet,
    useLoaderData,
    useLocation,
    useNavigate,
} from 'react-router';

const errorMessage = (error: unknown) =>
    error instanceof ApiError ? error.message : '暂时无法连接，请稍后重试。';

const desktopLayout = '(min-width: 1024px)';

function subscribeDesktop(callback: () => void) {
    const media = window.matchMedia(desktopLayout);
    media.addEventListener('change', callback);
    return () => media.removeEventListener('change', callback);
}

const isDesktop = () => window.matchMedia(desktopLayout).matches;

export function Workbench() {
    const initial = useLoaderData<Session>();
    const session = useQuery({ ...sessionQuery, initialData: initial });
    const client = useQueryClient();
    const navigate = useNavigate();
    const location = useLocation();
    const desktop = useSyncExternalStore(subscribeDesktop, isDesktop);
    const [sidebarPreference, setSidebarPreference] = useState<boolean>();
    const expanded = sidebarPreference ?? desktop;
    const exit = useMutation({
        mutationFn: logout,
        async onSuccess() {
            await client.cancelQueries();
            client.clear();
            await navigate('/login', { replace: true });
        },
    });
    if (session.error instanceof ApiError && session.error.status === 401) {
        return (
            <Navigate
                to={
                    '/login?' +
                    new URLSearchParams({
                        next: location.pathname + location.search,
                    })
                }
                replace
            />
        );
    }
    const account = session.data.account;
    const menu = ({ isActive }: { isActive: boolean }) =>
        isActive ? 'workbench-link workbench-link-active' : 'workbench-link';
    return (
        <div className="workbench-frame" data-sidebar={expanded}>
            <aside className="workbench-sidebar">
                <div className="workbench-sidebar-header">
                    <Link
                        to="/"
                        className="workbench-brand text-lg font-semibold"
                    >
                        Bento
                    </Link>
                    <button
                        type="button"
                        className="workbench-sidebar-toggle"
                        aria-controls="workbench-navigation"
                        aria-expanded={expanded}
                        aria-label={expanded ? '收起导航' : '展开导航'}
                        onClick={() => setSidebarPreference(!expanded)}
                    >
                        <svg
                            aria-hidden="true"
                            width="20"
                            height="20"
                            viewBox="0 0 24 24"
                            fill="none"
                            stroke="currentColor"
                            strokeWidth="1.6"
                        >
                            <rect x="3" y="4" width="18" height="16" rx="3" />
                            <path d="M9 4v16" />
                        </svg>
                    </button>
                </div>
                <nav
                    id="workbench-navigation"
                    aria-label="工作台导航"
                    className="workbench-navigation space-y-1"
                >
                    <NavLink end to="/" className={menu}>
                        新建任务
                    </NavLink>
                    <NavLink
                        to="/runs"
                        className={({ isActive }) =>
                            menu({
                                isActive:
                                    isActive ||
                                    location.pathname.startsWith('/tasks/'),
                            })
                        }
                    >
                        任务
                    </NavLink>
                    <NavLink
                        to="/workspaces"
                        className={({ isActive }) =>
                            menu({
                                isActive:
                                    isActive ||
                                    location.pathname.startsWith('/space/'),
                            })
                        }
                    >
                        Workspace
                    </NavLink>
                </nav>
            </aside>
            <div className="min-w-0">
                <header className="workbench-topbar">
                    <span className="text-sm font-medium text-zinc-600">
                        {location.pathname.startsWith('/space/') ||
                        location.pathname.startsWith('/workspaces')
                            ? '工作区'
                            : location.pathname === '/'
                              ? '工作台'
                              : '任务'}
                    </span>
                    <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm">
                        {import.meta.env.VITE_BENTO_KEYCLOAK_AUTH === '1' ? (
                            <>
                                <a
                                    className="workbench-account"
                                    href="/auth"
                                    aria-label="账号设置"
                                >
                                    {account}
                                </a>
                                <form method="post" action="/api/oidc/logout">
                                    <Button type="submit">退出登录</Button>
                                </form>
                            </>
                        ) : (
                            <>
                                <Link
                                    className="workbench-account"
                                    to="/account"
                                    aria-label="账号设置"
                                >
                                    {account}
                                </Link>
                                <Button
                                    type="button"
                                    disabled={exit.isPending}
                                    onClick={() => exit.mutate()}
                                >
                                    退出登录
                                </Button>
                            </>
                        )}
                    </div>
                </header>
                {exit.error && <Notice message={errorMessage(exit.error)} />}
                <Outlet context={account} />
            </div>
        </div>
    );
}
