"""The payout sum: covered amount, limit per claim, what is left of the year, excess (26)."""

from app.records import Cover, Sum


def worked_out(claimed: int, receipts: int, cover: Cover, year_left: int) -> Sum:
    covered = min(claimed, receipts)
    counted = min(covered, cover.limit_per_claim_cents, year_left)
    return Sum(
        claimed_cents=claimed,
        receipts_cents=receipts,
        covered_cents=covered,
        limit_per_claim_cents=cover.limit_per_claim_cents,
        year_left_cents=year_left,
        counted_cents=counted,
        excess_cents=cover.excess_cents,
        payout_cents=max(0, counted - cover.excess_cents),
    )
