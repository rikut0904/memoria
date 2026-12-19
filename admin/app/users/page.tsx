"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import api from "@/lib/api";
import { buildLoginUrl, getCurrentPathWithQuery } from "@/lib/backPath";
import { getErrorMessage } from "@/lib/getErrorMessage";
import GroupSwitchButton from "@/components/GroupSwitchButton";
import AppHeader from "@/components/AppHeader";

interface Subscription {
  complimentary: boolean;
  plan: "free" | "premium";
  status: string;
  current_period_end: string | null;
  cancel_at_period_end: boolean;
}

function contractLabel(subscription?: Subscription) {
  if (!subscription) return "未取得";
  const { status, plan, cancel_at_period_end } = subscription;
  if (status === "none")
    return subscription.complimentary ? "有料契約なし" : "無料";
  if (status === "past_due" || status === "unpaid") return "支払い遅延";
  if (status === "incomplete") return "決済待ち";
  if (status === "paused") return "一時停止";
  if (status === "canceled" || status === "incomplete_expired")
    return "契約終了";
  if (plan !== "premium") return "要確認";
  if (status === "trialing") return "無料体験";
  return cancel_at_period_end ? "解約予定" : "契約中";
}

interface User {
  subscription?: Subscription;
  id: number;
  email: string;
  display_name: string;
  role: string;
  firebase_uid: string;
  created_at: string;
}

type UpdateUserRoleRequest = {
  role: string;
};

export default function UsersManagementPage() {
  const router = useRouter();
  const [users, setUsers] = useState<User[]>([]);
  const [saving, setSaving] = useState<number | null>(null);
  const [filter, setFilter] = useState("すべて");
  const [loading, setLoading] = useState(true);
  const [currentUser, setCurrentUser] = useState<User | null>(null);

  useEffect(() => {
    const fetchUsers = async () => {
      try {
        const meRes = await api.get("/me");
        setCurrentUser(meRes.data);

        if (meRes.data.role !== "admin") {
          router.push("/");
          return;
        }

        const usersRes = await api.get("/users");
        setUsers(usersRes.data || []);
      } catch (error) {
        console.error("Failed to fetch data:", error);
        router.push(buildLoginUrl(getCurrentPathWithQuery()));
      } finally {
        setLoading(false);
      }
    };

    fetchUsers();
  }, [router]);

  const togglePremium = async (user: User) => {
    const enabled = !user.subscription?.complimentary;
    const action = enabled ? "付与" : "解除";
    if (
      !confirm(
        `${user.email} の無料 Premium 特典を${action}しますか？\n既存の Stripe 契約と請求は変更されません。`,
      )
    )
      return;
    setSaving(user.id);
    try {
      await api.patch(`/users/${user.id}/complimentary-premium`, { enabled });
      try {
        const response = await api.get<User[]>("/users");
        setUsers(response.data);
        setFilter("すべて");
      } catch {
        alert("特典を更新しました。一覧を再読み込みしてください。");
      }
    } catch (error) {
      alert(getErrorMessage(error, "無料特典を更新できませんでした"));
    } finally {
      setSaving(null);
    }
  };

  const handleRoleChange = async (userId: number, newRole: string) => {
    if (!confirm(`このユーザーのロールを「${newRole}」に変更しますか？`)) {
      return;
    }

    try {
      const payload: UpdateUserRoleRequest = { role: newRole };
      await api.patch(`/users/${userId}/role`, payload);
      // ユーザーリストを更新
      const usersRes = await api.get("/users");
      setUsers(usersRes.data || []);
      alert("ロールを更新しました");
    } catch (error) {
      console.error("Failed to update role:", error);
      alert("ロールの更新に失敗しました");
    }
  };

  const handleDeleteUser = async (userId: number, email: string) => {
    if (
      !confirm(`ユーザー「${email}」を削除しますか？この操作は取り消せません。`)
    ) {
      return;
    }

    try {
      await api.delete(`/users/${userId}`);
      // ユーザーリストを更新
      setUsers(users.filter((u) => u.id !== userId));
      setFilter("すべて");
      alert("ユーザーを削除しました");
    } catch (error) {
      console.error("Failed to delete user:", error);
      alert(getErrorMessage(error, "ユーザーの削除に失敗しました"));
    }
  };

  if (loading) {
    return (
      <div className="min-h-screen flex items-center justify-center">
        <p className="text-gray-600">読み込み中...</p>
      </div>
    );
  }

  const labels = [
    ...new Set(users.map((user) => contractLabel(user.subscription))),
  ];
  const visible =
    filter === "すべて"
      ? users
      : filter === "特典付与中"
        ? users.filter((user) => user.subscription?.complimentary)
        : users.filter((user) => contractLabel(user.subscription) === filter);
  return (
    <div className="min-h-screen admin">
      <AppHeader
        displayName={currentUser?.display_name}
        email={currentUser?.email}
        right={
          <>
            <GroupSwitchButton label="グループ一覧へ" />
          </>
        }
      />

      <main className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-8">
        <div className="mb-6">
          <div className="border-b border-gray-200">
            <nav className="-mb-px flex space-x-8">
              <button
                onClick={() => router.push("/")}
                className="border-b-2 border-transparent py-4 px-1 text-sm font-medium text-gray-500 hover:text-gray-700 hover:border-gray-300"
              >
                管理トップ
              </button>
              <button
                onClick={() => router.push("/users")}
                className="border-b-2 border-primary-500 py-4 px-1 text-sm font-medium text-primary-600"
              >
                ユーザー管理
              </button>
            </nav>
          </div>
        </div>

        <div className="mb-6 flex flex-wrap items-end justify-between gap-4">
          <div>
            <h2 className="text-2xl font-semibold text-gray-800">
              ユーザー管理
            </h2>
            <p className="text-sm text-gray-600" aria-live="polite">
              全{users.length}人中 {visible.length}人を表示
            </p>
          </div>
          <label className="flex items-center gap-3 text-sm text-gray-700">
            契約状況
            <select
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              className="rounded-lg border border-gray-300 bg-white px-3 py-2"
            >
              {["すべて", "特典付与中", ...labels].map((label) => (
                <option key={label}>{label}</option>
              ))}
            </select>
          </label>
        </div>

        <div className="overflow-x-auto rounded-lg border border-gray-200 bg-white">
          <table className="block w-full text-left text-sm lg:table">
            <thead className="sr-only lg:not-sr-only bg-gray-50 text-xs text-gray-600">
              <tr>
                {["ユーザー", "契約状況", "ロール", "登録日", "操作"].map(
                  (title) => (
                    <th
                      key={title}
                      scope="col"
                      className="whitespace-nowrap px-4 py-3 font-medium"
                    >
                      {title}
                    </th>
                  ),
                )}
              </tr>
            </thead>
            <tbody className="block lg:table-row-group divide-y divide-gray-200">
              {visible.map((user) => (
                <tr
                  key={user.id}
                  className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 p-4 lg:table-row"
                >
                  <td className="col-span-2 break-words lg:px-4 lg:py-4 text-gray-900">
                    <div className="font-medium">
                      {user.display_name}{" "}
                      <span className="text-xs text-gray-500">#{user.id}</span>
                    </div>
                    <div className="mt-1 lg:max-w-56 break-all text-xs text-gray-600">
                      {user.email}
                    </div>
                  </td>
                  <td className="whitespace-nowrap lg:px-4 lg:py-4 text-gray-900">
                    <div className="flex items-center gap-2 font-medium">
                      <span
                        aria-hidden="true"
                        className={`h-2 w-2 rounded-full ${user.subscription?.plan === "premium" ? "bg-emerald-500" : ["past_due", "unpaid", "incomplete"].includes(user.subscription?.status ?? "") ? "bg-amber-500" : "bg-gray-400"}`}
                      />
                      {contractLabel(user.subscription)}
                    </div>
                    {user.subscription?.current_period_end &&
                      ["active", "trialing"].includes(
                        user.subscription.status,
                      ) && (
                        <div className="mt-1 text-xs text-gray-600">
                          {user.subscription.cancel_at_period_end
                            ? "終了予定"
                            : "期間末"}{" "}
                          {new Date(
                            user.subscription.current_period_end,
                          ).toLocaleDateString("ja-JP", {
                            timeZone: "Asia/Tokyo",
                          })}
                        </div>
                      )}
                    {user.subscription?.complimentary && (
                      <p className="mt-1 text-xs font-medium text-purple-700">
                        無料特典あり
                      </p>
                    )}
                    {user.subscription && (
                      <button
                        type="button"
                        disabled={saving !== null}
                        className="mt-1 py-1 text-xs text-purple-700 underline underline-offset-4 disabled:opacity-50"
                        onClick={() => togglePremium(user)}
                      >
                        {saving === user.id
                          ? "更新中…"
                          : user.subscription.complimentary
                            ? "無料特典を解除"
                            : "無料特典を付与"}
                      </button>
                    )}
                  </td>
                  <td className="lg:px-4 lg:py-4 whitespace-nowrap">
                    {user.role === "admin" ? (
                      <span className="px-2 inline-flex text-xs leading-5 font-semibold rounded-full bg-green-100 text-green-800">
                        管理者
                      </span>
                    ) : (
                      <span className="px-2 inline-flex text-xs leading-5 font-semibold rounded-full bg-gray-100 text-gray-800">
                        通常
                      </span>
                    )}
                  </td>
                  <td className="lg:px-4 lg:py-4 whitespace-nowrap text-xs text-gray-500">
                    <span className="lg:hidden">登録日 </span>
                    {new Date(user.created_at).toLocaleDateString("ja-JP")}
                  </td>
                  <td className="lg:px-4 lg:py-4 whitespace-nowrap text-sm font-medium space-x-3">
                    {user.role === "admin" ? (
                      <button
                        onClick={() => handleRoleChange(user.id, "member")}
                        className="text-yellow-600 hover:text-yellow-900"
                        disabled={currentUser?.id === user.id}
                      >
                        通常に降格
                      </button>
                    ) : (
                      <button
                        onClick={() => handleRoleChange(user.id, "admin")}
                        className="text-green-600 hover:text-green-900"
                      >
                        管理者に昇格
                      </button>
                    )}
                    <button
                      onClick={() => handleDeleteUser(user.id, user.email)}
                      className="text-red-600 hover:text-red-900"
                      disabled={currentUser?.id === user.id}
                    >
                      削除
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </main>
    </div>
  );
}
