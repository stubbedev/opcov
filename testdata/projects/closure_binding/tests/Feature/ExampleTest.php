<?php

beforeEach(function () {
    $this->signIn();
});

beforeAll(function () {
    static::boot();
});

test('signs in', function () {
    $this->signIn();
});

it('signs in again', fn () => $this->signIn());

describe('group', function () {
    $this->signIn();
});

test('keeps its secret', function () {
    return $this->secret;
});
