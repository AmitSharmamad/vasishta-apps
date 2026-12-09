//! What shops, payers and other banks do; the customer has no part in it.

use crate::book::{amount, iban, name, reference, Book, Made};
use crate::days::next_working;
use crate::morning::Party;
use crate::records::{
    AccountName, CardPayment, CardStatus, CloseAccount, Entry, MoneyIn, NewCardPayment,
};
use crate::refused::Refused;

impl Book {
    /// A shop charges the card; the payment is held or declined (30, 31).
    pub fn charge_card(&mut self, new: &NewCardPayment) -> Result<CardPayment, Refused> {
        let shop = name("shop", &new.shop)?;
        amount(new.cents)?;
        reference(&new.reference)?;
        let declined = self.card.frozen || new.cents > self.available(AccountName::Current);
        let today = self.today();
        let second = next_working(&self.holidays, next_working(&self.holidays, today));
        let payment = CardPayment {
            id: format!("card_{}", self.card_payments.len() + 1),
            status: if declined {
                CardStatus::Declined
            } else {
                CardStatus::Pending
            },
            shop,
            cents: new.cents,
            reference: new.reference.clone(),
            day: today,
            settles: (!declined).then_some(second),
        };
        self.made.push(Made::Card(self.card_payments.len()));
        self.card_payments.push(payment.clone());
        Ok(payment)
    }

    pub fn receive(&mut self, new: &MoneyIn) -> Result<Entry, Refused> {
        let party = Party {
            name: name("payer", &new.payer)?,
            iban: iban(&new.iban)?,
        };
        amount(new.cents)?;
        reference(&new.reference)?;
        Ok(self.write(AccountName::Current, party, &new.reference, new.cents, None))
    }

    /// The closed account's IBAN; closing it again changes nothing.
    pub fn close_account(&mut self, new: &CloseAccount) -> Result<String, Refused> {
        let iban = iban(&new.iban)?;
        if [&self.ibans.current, &self.ibans.savings].contains(&&iban) {
            let message = "the customer's own accounts can't be closed";
            return Err(Refused::invalid("BAD_IBAN", message));
        }
        self.closed.insert(iban.clone());
        Ok(iban)
    }
}
