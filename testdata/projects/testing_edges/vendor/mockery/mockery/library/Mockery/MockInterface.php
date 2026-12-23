<?php

namespace Mockery;

interface MockInterface
{
    public function shouldReceive(...$methodNames);

    public function allows($something = []);

    public function expects($something = null);

    public function shouldHaveReceived($method = null, $args = null);

    public function makePartial();
}
