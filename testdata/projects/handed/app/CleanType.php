<?php

namespace App;

enum CleanType: string
{
    case ADMIN = 'admin';
    case NORMAL = 'normal';
    case SHARED = 'shared';
}
