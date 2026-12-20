<?php

namespace Acme;

final class Included
{
}

function included(): Included
{
    return new Included();
}
