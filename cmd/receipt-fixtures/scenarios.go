package main

import (
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/shopspring/decimal"
)

var scenarios = []string{"short-grocery", "dense-grocery", "long-grocery", "hardware", "fuel"}

type department struct {
	name     string
	products []product
}

var groceryDepartments = []department{
	{"OBST UND GEMÜSE", []product{{"Äpfel Elstar", 0, 149}, {"Möhren 1 kg", 0, 159}, {"Strauchtomaten", 0, 239}, {"Mini Gurken", 0, 179}, {"Petersilie", 0, 89}}},
	{"KÜHLREGAL", []product{{"Hähnchen Nug", 0, 349}, {"Jogh Natur", 0, 79}, {"Bio Eier 6 St", 0, 319}, {"Frischkäse Kr", 0, 159}, {"Butter mild", 0, 219}}},
	{"BROT UND VORRAT", []product{{"Roggenbrot", 0, 249}, {"Haferflocken", 0, 119}, {"Penne Rigate", 0, 99}, {"Kichererbsen", 0, 129}, {"Oliven grün", 0, 239}}},
	{"HAUSHALT", []product{{"Spülmittel Lim", 1, 199}, {"Küchenrolle", 1, 259}, {"Schwamm 3er", 1, 159}, {"Müllbeutel 35 L", 1, 249}, {"Klarspüler", 1, 189}}},
}

var hardwareProducts = []product{
	{"Dübel 8x40 20 St", 0, 349}, {"Schr TX20 4x40", 0, 229}, {"Malerband 25 mm", 0, 279},
	{"Schleifbl K120", 0, 499}, {"Eckwinkel 40 mm", 0, 119}, {"Kabelbinder 200", 0, 259},
	{"Holzleim 250 g", 0, 639}, {"Farbrolle 10 cm", 0, 329},
}

func chooseScenario(seed uint64, name string) (string, receipt, storeProfile, error) {
	if name == "" {
		name = "short-grocery"
	}
	if name == "mixed" {
		r := rand.New(rand.NewPCG(seed, 20))
		name = scenarios[r.IntN(len(scenarios))]
	}
	if name == "short-grocery" {
		value, store := shortGrocery(seed)
		return name, value, store, nil
	}
	r := rand.New(rand.NewPCG(seed, 21))
	date := time.Date(2026, 1, 1+r.IntN(365), 7+r.IntN(13), r.IntN(60), 0, 0, time.UTC)
	value := receipt{
		Confidence: 100, Currency: "EUR", Category: "grocery", PaymentMethod: "cash", marks: true,
		Date: date.Format(time.DateOnly), Time: date.Format("15:04"), printedDate: date.Format("02.01.2006"),
		Taxes: []taxLine{{Name: "MWST A", Rate: decimal.New(7, -2)}, {Name: "MWST B", Rate: decimal.New(19, -2)}},
	}
	var store storeProfile
	switch name {
	case "competing-totals":
		store = groceryStores[r.IntN(len(groceryStores))]
		value.Taxes = value.Taxes[:1]
		for _, item := range []product{{"Bio Honig", 0, 699}, {"Bergkäse", 0, 449}, {"Obstmix", 0, 482}} {
			value.addItem(item, decimal.NewFromInt(1), decimal.New(item.cents, -2), "", "", false)
		}
		coupon := decimal.New(250, -2)
		value.DiscountTotal = &coupon
	case "glare-recovered", "glare-missing":
		store = groceryStores[r.IntN(len(groceryStores))]
		for _, item := range []product{{"Haferdrink", 0, 129}, {"Möhren 1 kg", 0, 159}, {"Roggenbrot", 0, 249},
			{"Jogh Natur", 0, 89}, {"Küchenrolle", 1, 259}, {"Spülmittel Lim", 1, 199}} {
			value.addItem(item, decimal.NewFromInt(1), decimal.New(item.cents+int64(r.IntN(21)), -2), "", "", false)
		}
	case "repeated-items":
		store = groceryStores[r.IntN(len(groceryStores))]
		one := decimal.NewFromInt(1)
		for _, item := range []product{{"Roggenbrot", 0, 249}, {"Jogh Natur", 0, 79}, {"Jogh Natur", 0, 79}} {
			value.addItem(item, one, decimal.New(item.cents, -2), "", "", false)
		}
		for range 20 {
			value.addItem(product{"Energy Drink", 1, 89}, one, decimal.New(89, -2), "", "", false)
			value.addItem(product{"Pfand", 1, 25}, one, decimal.New(25, -2), "", "", false)
		}
		for _, item := range []product{{"Küchenrolle", 1, 259}, {"Butter mild", 0, 219}} {
			value.addItem(item, one, decimal.New(item.cents, -2), "", "", false)
		}
	case "dense-grocery", "long-grocery":
		store = groceryStores[r.IntN(len(groceryStores))]
		count := 22 + r.IntN(10)
		if name == "long-grocery" {
			count = 100
		}
		addGroceryDepartments(&value, count, r)
		value.notice = []string{"Mit * markierte Artikel sind", "nicht rabattfähig.", "Verkauf im Namen und auf Rechnung", "von Proviantfabel, Erlenring 4,", "00000 Musterhain."}
	case "hardware":
		store = storeProfile{"WERK & WINKEL", "Zapfenstieg 12", "00000 Fabelrode", "Mo–Sa 07:00–20:00"}
		value.Category = "other"
		value.Taxes = []taxLine{{Name: "MWST A", Rate: decimal.New(19, -2)}}
		for i, index := range r.Perm(len(hardwareProducts))[:4+r.IntN(4)] {
			item := hardwareProducts[index]
			value.addItem(item, decimal.NewFromInt(int64(1+r.IntN(5))), decimal.New(item.cents, -2), "ARTIKEL", "", i == 2)
		}
		value.footerAd = "FARBWOCHEN: PROBE 2,50 EUR"
	case "fuel":
		store = storeProfile{"ZAPFENBOGEN TANK", "Kolbenweg 5", "00000 Beispielgrund", "Täglich 00:00–24:00"}
		value.Category, value.PaymentMethod = "fuel", "debit_card"
		value.Taxes = []taxLine{{Name: "MWST A", Rate: decimal.New(19, -2)}}
		value.addItem(product{label: "Super E10"}, decimal.New(int64(2200+r.IntN(3400)), -2),
			decimal.New(int64(169+r.IntN(21)), -2), "ZAPFSÄULE 04", " L", false)
		value.addItem(product{label: "Kaffee klein"}, decimal.NewFromInt(1), decimal.New(249, -2), "SHOP", "", false)
		value.footerAd = "AUTOWÄSCHE AB 8,90 EUR"
	default:
		return "", receipt{}, storeProfile{}, fmt.Errorf("unknown scenario %q", name)
	}
	value.MerchantName, value.MerchantAddress = store.name, store.street+", "+store.city
	value.totalTaxes()
	return name, value, store, nil
}

func addGroceryDepartments(receipt *receipt, count int, r *rand.Rand) {
	for i := range count {
		group := groceryDepartments[i*len(groceryDepartments)/count]
		item := group.products[r.IntN(len(group.products))]
		quantity := decimal.NewFromInt(int64(1 + r.IntN(4)))
		price := decimal.New(item.cents, -2)
		if i == 30 {
			previous := receipt.LineItems[i-1]
			item.label, item.vatGroup = previous.Description, previous.vatGroup
			quantity, price = decimal.RequireFromString(previous.Quantity.String()), previous.UnitPrice
		}
		receipt.addItem(item, quantity, price, group.name, "", i%10 == 3 || i%10 == 4)
	}
}
