<?php

namespace Acme;

class Used
{
    public function make(): Signature
    {
        return new InBody();
    }
}
