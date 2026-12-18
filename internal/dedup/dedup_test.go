package dedup

import (
	"testing"

	"bas-catalog/internal/compat"
)

func num(v float64) compat.CanonParam { return compat.CanonParam{Low: &v} }

func TestShopResellsBrand(t *testing.T) {
	a := Item{ID: 1, Name: "MN501-S KV300", Maker: "T-Motor", Category: "motor", FromMaker: true,
		Specs: map[string]compat.CanonParam{"kv": num(300), "weight": num(170)}}
	b := Item{ID: 2, Name: "T-Motor MN501-S 300KV Brushless Motor for Agricultural Drone", Maker: "RCDrone", Category: "motor",
		Specs: map[string]compat.CanonParam{"kv": num(300)}}
	if ok, why := Same(a, b); !ok {
		t.Fatalf("shop listing of a brand model should match (%s)", why)
	}
}

func TestDifferentKVIsDifferentModel(t *testing.T) {
	a := Item{ID: 1, Name: "XING2 2207 1750KV", Maker: "iFlight", Category: "motor"}
	b := Item{ID: 2, Name: "XING2 2207 1855KV", Maker: "iFlight", Category: "motor"}
	if ok, _ := Same(a, b); ok {
		t.Fatal("different KV variants must not merge")
	}
}

func TestConflictingSpecsNeverMerge(t *testing.T) {
	a := Item{ID: 1, Name: "Tattu 22000mAh 6S 25C", Maker: "Tattu", Category: "battery",
		Specs: map[string]compat.CanonParam{"weight": num(2460)}}
	b := Item{ID: 2, Name: "Tattu 22000mAh 6S 25C Lipo Battery", Maker: "Tattu", Category: "battery",
		Specs: map[string]compat.CanonParam{"weight": num(3100)}}
	if ok, _ := Same(a, b); ok {
		t.Fatal("contradicting weight must block a merge")
	}
}

func TestGenericCodeAcrossBrands(t *testing.T) {
	a := Item{ID: 1, Name: "F405 Flight Controller", Maker: "BrandA", Category: "flight_controller"}
	b := Item{ID: 2, Name: "F405 Flight Controller", Maker: "BrandB", Category: "flight_controller"}
	if ok, _ := Same(a, b); ok {
		t.Fatal("a generic F405 board from two brands is two products")
	}
}

func TestSameMakerTitleVariants(t *testing.T) {
	a := Item{ID: 1, Name: "GEPRC SPEEDX2 2306.5 2450KV Motor", Maker: "GEPRC", Category: "motor"}
	b := Item{ID: 2, Name: "GEPRC SPEEDX2 2306.5-2450KV Motor (Black)", Maker: "GEPRC", Category: "motor"}
	if ok, why := Same(a, b); !ok {
		t.Fatalf("title variants of one model should merge (%s)", why)
	}
	gs := Find([]Item{a, b, {ID: 3, Name: "GEPRC SPEEDX2 2306.5 1850KV Motor", Maker: "GEPRC", Category: "motor"}})
	if len(gs) != 1 || len(gs[0].Members) != 2 {
		t.Fatalf("groups = %+v", gs)
	}
}

func TestEditionsStayApart(t *testing.T) {
	pairs := [][2]string{
		{"Ranger Nano 2.4GHZ ELRS Module", "Ranger Micro 2.4GHZ ELRS Module"},
		{"X25 EVO Intelligent Controller", "X25 MEGA Industrial-Grade Intelligent Controller"},
		{"Gens ace 1200mAh 3S 25C Lipo Battery Deans Plug", "Gens ace 1200mAh 3S 25C Lipo Battery Tamiya Plug"},
	}
	for _, p := range pairs {
		a := Item{ID: 1, Name: p[0], Maker: "M", Category: "rx"}
		b := Item{ID: 2, Name: p[1], Maker: "M", Category: "rx"}
		if ok, _ := Same(a, b); ok {
			t.Errorf("%q and %q are different editions", p[0], p[1])
		}
	}
}

func TestSameRatingsDifferentBrands(t *testing.T) {
	a := Item{ID: 1, Name: "CNHL Black Series 2200mAh 14.8V 4S Lipo Battery 30C with XT60", Maker: "CNHL", Category: "battery",
		Specs: map[string]compat.CanonParam{"capacity": num(2200), "cells": num(4), "c_rating": num(30)}}
	b := Item{ID: 2, Name: "Gens ace 2200mAh 4S 30C 14.8V Lipo Battery XT60 Plug Soaring", Maker: "Gens Ace", Category: "battery",
		Specs: map[string]compat.CanonParam{"capacity": num(2200), "cells": num(4), "c_rating": num(30)}}
	if ok, _ := Same(a, b); ok {
		t.Fatal("two brands' packs with equal ratings are different products")
	}
	c := Item{ID: 3, Name: "HQ Ultralight Whoop Prop 1.6X1.1X3(40MM) (2CW+2CCW)-Poly Carbonate", Maker: "HQProp", Category: "propeller",
		Specs: map[string]compat.CanonParam{"diameter": num(40.6)}}
	d := c
	d.ID, d.Maker = 4, "MAD Motor"
	if ok, why := Same(c, d); !ok {
		t.Fatalf("identical title at a shop should match (%s)", why)
	}
}

func TestLineVariantsStayApart(t *testing.T) {
	pairs := [][2]string{
		{"62XX Multirotor Drone Motor", "62XX VTOL Drone Motor"},
		{"XRotor Pro H60A 14S BLDC", "XRotor Pro H60A 14S FOC"},
		{"DroneCAN H-RTK F9P Helical", "DroneCAN H-RTK F9P Rover"},
		{"DarwinFPV 6S 1300mAh Waterproof Lipo Battery", "DarwinFPV 6S 1300mAh Lipo Battery"},
	}
	for _, p := range pairs {
		a := Item{ID: 1, Name: p[0], Maker: "M", Category: "motor"}
		b := Item{ID: 2, Name: p[1], Maker: "M", Category: "motor"}
		if ok, _ := Same(a, b); ok {
			t.Errorf("%q and %q are different products", p[0], p[1])
		}
	}
}

func TestShopWordsMerge(t *testing.T) {
	a := Item{ID: 1, Name: "BetaFPV Pavo20 Brushless Whoop Frame BLOWOUT", Maker: "BetaFPV", Category: "frame"}
	b := Item{ID: 2, Name: "Pavo20 Brushless Whoop Frame", Maker: "BetaFPV", Category: "frame"}
	if ok, why := Same(a, b); !ok {
		t.Fatalf("BLOWOUT label is not a different product (%s)", why)
	}
}
