<?php

use function Pest\Laravel\get;
use function Pest\Laravel\postJson;

it('lists orders', function () {
    $this->get(route('orders.index'));
});

test('stores through the plugin', function () {
    postJson('/orders');
});

describe('fluent calls', function () {
    it('shows and creates', function () {
        $this->withHeaders([])->getJson(route('orders.show', 1));
        get('/orders/create');
    });
});
