CREATE TABLE billing_customers (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    customer_id TEXT NOT NULL UNIQUE
);

CREATE TABLE billing_subscriptions (
    subscription_id TEXT PRIMARY KEY,
    customer_id TEXT NOT NULL REFERENCES billing_customers(customer_id) ON DELETE CASCADE,
    status TEXT NOT NULL,
    current_period_end TIMESTAMPTZ NOT NULL,
    cancel_at_period_end BOOLEAN NOT NULL
);
CREATE INDEX billing_subscriptions_customer_idx ON billing_subscriptions(customer_id);
